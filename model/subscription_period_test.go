package model

import (
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestSubscriptionDatabaseMatrix(t *testing.T) {
	cfg := struct {
		MysqlDsn    string `json:"mysqlDsn"`
		PostgresDsn string `json:"postgresDsn"`
	}{}
	if path := os.Getenv("SUBSCRIPTION_TEST_DATABASES"); path != "" {
		if os.Getenv("SUBSCRIPTION_TEST_ALLOW_DROP") != "1" {
			t.Fatal("matrix drops fixture tables; set SUBSCRIPTION_TEST_ALLOW_DROP=1 only for isolated test databases")
		}
		f, err := os.Open(path)
		require.NoError(t, err)
		defer f.Close()
		require.NoError(t, common.DecodeJson(f, &cfg))
	}
	cases := []struct {
		name      string
		dialector gorm.Dialector
		kind      common.DatabaseType
	}{
		{"sqlite", sqlite.Open(":memory:"), common.DatabaseTypeSQLite},
	}
	if cfg.MysqlDsn != "" {
		cases = append(cases, struct {
			name      string
			dialector gorm.Dialector
			kind      common.DatabaseType
		}{"mysql", mysql.Open(cfg.MysqlDsn), common.DatabaseTypeMySQL})
	}
	if cfg.PostgresDsn != "" {
		cases = append(cases, struct {
			name      string
			dialector gorm.Dialector
			kind      common.DatabaseType
		}{"postgres", postgres.Open(cfg.PostgresDsn), common.DatabaseTypePostgreSQL})
	}
	originalDB, originalLog := DB, LOG_DB
	defer func() {
		DB, LOG_DB = originalDB, originalLog
		common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
		initCol()
	}()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db, err := gorm.Open(tc.dialector, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			defer sqlDB.Close()
			sqlDB.SetMaxOpenConns(1)
			if tc.name != "sqlite" {
				sqlDB.SetMaxOpenConns(4)
			}
			DB, LOG_DB = db, db
			common.SetDatabaseTypes(tc.kind, tc.kind)
			initCol()
			if tc.name != "sqlite" {
				var version string
				require.NoError(t, db.Raw("SELECT version()").Scan(&version).Error)
				t.Log(version)
			}
			models := []any{&SubscriptionPreConsumeRecord{}, &SubscriptionQuotaPeriod{}, &UserSubscription{}, &SubscriptionPlan{}}
			require.NoError(t, db.Migrator().DropTable(models...))
			require.NoError(t, db.AutoMigrate(models...))
			now, err := subscriptionDBTime(db)
			require.NoError(t, err)
			plan := &SubscriptionPlan{Id: 101, Title: "daily", PriceAmount: 12.5, TotalAmount: 1000, DurationUnit: SubscriptionDurationMonth, DurationValue: 1, QuotaResetPeriod: SubscriptionResetDaily}
			require.NoError(t, db.Create(plan).Error)
			for i, next := range []int64{0, now - 1, now + 3600} {
				sub := &UserSubscription{Id: 201 + i, UserId: 301 + i, PlanId: plan.Id, AmountTotal: 1000, AmountUsed: 400, StartTime: now - 86400, EndTime: now + 864000, Status: "active", LastResetTime: now - 86400, NextResetTime: next}
				require.NoError(t, db.Create(sub).Error)
			}
			legacyRecord := &SubscriptionPreConsumeRecord{RequestId: "legacy-request", UserId: 301, UserSubscriptionId: 201, PreConsumed: 40, Status: "consumed"}
			require.NoError(t, db.Create(legacyRecord).Error)
			// Representative released schema: remove every new column/table, upgrade twice.
			require.NoError(t, db.Migrator().DropTable(&SubscriptionQuotaPeriod{}))
			require.NoError(t, db.Migrator().DropColumn(&UserSubscription{}, "QuotaGeneration"))
			require.NoError(t, db.Migrator().DropColumn(&UserSubscription{}, "DailyResetVersion"))
			require.NoError(t, db.Migrator().DropColumn(&SubscriptionPreConsumeRecord{}, "QuotaGeneration"))
			for range 2 {
				require.NoError(t, db.AutoMigrate(models...))
				require.NoError(t, MigrateDailySubscriptionSchedules())
			}
			for id := 201; id <= 203; id++ {
				sub := getSubscriptionResetSub(t, id)
				assert.EqualValues(t, 400, sub.AmountUsed)
				assert.EqualValues(t, 1000, sub.AmountTotal)
				assert.Equal(t, now+864000, sub.EndTime)
				assert.Equal(t, now-86400, sub.LastResetTime)
				assert.Equal(t, calcNextResetTime(time.Unix(now, 0), plan, sub.EndTime), sub.NextResetTime)
				assert.Zero(t, sub.QuotaGeneration)
			}
			var migratedRecord SubscriptionPreConsumeRecord
			require.NoError(t, db.Where("request_id = ?", "legacy-request").First(&migratedRecord).Error)
			assert.EqualValues(t, 40, migratedRecord.PreConsumed)
			assert.Zero(t, migratedRecord.QuotaGeneration)
			for i, period := range []string{SubscriptionResetWeekly, SubscriptionResetMonthly, SubscriptionResetCustom, SubscriptionResetNever} {
				other := &SubscriptionPlan{Id: 110 + i, Title: period, QuotaResetPeriod: period, QuotaResetCustomSeconds: 86400}
				require.NoError(t, db.Create(other).Error)
				sub := &UserSubscription{Id: 210 + i, UserId: 310 + i, PlanId: other.Id, Status: "active", AmountTotal: 1000, AmountUsed: 400, StartTime: now - 86400, EndTime: now + 864000, LastResetTime: now - 86400, NextResetTime: now + 5000}
				require.NoError(t, db.Create(sub).Error)
				require.NoError(t, MigrateDailySubscriptionSchedules())
				after := getSubscriptionResetSub(t, sub.Id)
				assert.Equal(t, sub.NextResetTime, after.NextResetTime)
				assert.Equal(t, sub.LastResetTime, after.LastResetTime)
				assert.Equal(t, sub.AmountUsed, after.AmountUsed)
				assert.Zero(t, after.DailyResetVersion)
			}
			// Lazy admission migrates overdue legacy usage without granting quota.
			require.NoError(t, db.Model(&UserSubscription{}).Where("id = ?", 203).Updates(map[string]any{"daily_reset_version": 0, "next_reset_time": now - 1}).Error)
			lazy, err := PreConsumeUserSubscription("lazy-migrate", 303, "", 0, 50)
			require.NoError(t, err)
			assert.EqualValues(t, 450, lazy.AmountUsedAfter)
			assert.Zero(t, lazy.QuotaGeneration)
			require.NoError(t, db.Model(&UserSubscription{}).Where("id = ?", 203).Updates(map[string]any{"next_reset_time": now - 1}).Error)
			lazy, err = PreConsumeUserSubscription("lazy-new-period", 303, "", 0, 25)
			require.NoError(t, err)
			assert.EqualValues(t, 25, lazy.AmountUsedAfter)
			assert.EqualValues(t, 1, lazy.QuotaGeneration)
			// Two equal expirations select the lower ID; retries keep original generation.
			require.NoError(t, db.Model(&UserSubscription{}).Where("id = ?", 202).Update("user_id", 301).Error)
			reserved, err := PreConsumeUserSubscription("old-request", 301, "", 0, 100)
			require.NoError(t, err)
			assert.Equal(t, 201, reserved.UserSubscriptionId)
			require.NoError(t, ReserveSubscriptionPreConsume("old-request", 50))
			require.NoError(t, db.Model(&UserSubscription{}).Where("id = ?", 201).Updates(map[string]any{"last_reset_time": now - 172800, "next_reset_time": now - 1}).Error)
			count, err := ResetDueSubscriptions(200)
			require.NoError(t, err)
			assert.Equal(t, 1, count)
			assert.Zero(t, getSubscriptionResetSub(t, 201).AmountUsed)
			retry, err := PreConsumeUserSubscription("old-request", 301, "", 0, 999)
			require.NoError(t, err)
			assert.EqualValues(t, 0, retry.QuotaGeneration)
			assert.EqualValues(t, 150, retry.PreConsumed)
			require.NoError(t, PostConsumeUserSubscriptionDelta(201, 25, reserved.QuotaGeneration))
			require.NoError(t, ReserveSubscriptionPreConsume("old-request", 20))
			current, err := PreConsumeUserSubscription("new-request", 301, "", 0, 100)
			require.NoError(t, err)
			assert.EqualValues(t, 1, current.QuotaGeneration)
			require.NoError(t, RefundSubscriptionPreConsume("old-request"))
			require.NoError(t, RefundSubscriptionPreConsume("old-request"))
			assert.EqualValues(t, 100, getSubscriptionResetSub(t, 201).AmountUsed)
			var history SubscriptionQuotaPeriod
			require.NoError(t, db.Where("user_subscription_id = ? AND generation = ?", 201, 0).First(&history).Error)
			assert.EqualValues(t, 425, history.AmountUsed)
			require.Error(t, PostConsumeUserSubscriptionDelta(201, 1000, 0))
			_, err = PreConsumeUserSubscription("old-request", 999, "", 0, 1)
			require.Error(t, err)
			// Admin reset without schedule advancement still isolates outstanding requests.
			before := getSubscriptionResetSub(t, 201)
			_, err = AdminResetUserSubscriptionsByPlan(301, plan.Id, false)
			require.NoError(t, err)
			after := getSubscriptionResetSub(t, 201)
			assert.Equal(t, before.NextResetTime, after.NextResetTime)
			assert.Equal(t, before.QuotaGeneration+1, after.QuotaGeneration)
			require.NoError(t, RefundSubscriptionPreConsume("new-request"))
			assert.Zero(t, getSubscriptionResetSub(t, 201).AmountUsed)
			// Inactive/expired rows never receive quota, worker or lazy path.
			for i, status := range []string{"cancelled", "active"} {
				sub := &UserSubscription{Id: 401 + i, UserId: 401 + i, PlanId: plan.Id, AmountTotal: 1000, AmountUsed: 900, StartTime: now - 86400, EndTime: now - 1, Status: status, LastResetTime: now - 86400, NextResetTime: now - 1, DailyResetVersion: 1}
				require.NoError(t, db.Create(sub).Error)
				require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return maybeResetUserSubscriptionWithPlanTx(tx, sub, plan, now) }))
				assert.EqualValues(t, 900, getSubscriptionResetSub(t, sub.Id).AmountUsed)
			}
			if tc.name != "sqlite" {
				// Hold admission behind a row lock until expiry; PostgreSQL transaction-start NOW would incorrectly grant.
				fresh, err := subscriptionDBTime(db)
				require.NoError(t, err)
				sub := &UserSubscription{Id: 501, UserId: 501, PlanId: plan.Id, AmountTotal: 1000, AmountUsed: 900, StartTime: fresh - 86400, EndTime: fresh + 2, Status: "active", LastResetTime: fresh - 86400, NextResetTime: fresh - 1, DailyResetVersion: 1}
				require.NoError(t, db.Create(sub).Error)
				blocker := db.Begin()
				require.NoError(t, blocker.Error)
				var locked UserSubscription
				require.NoError(t, lockForUpdate(blocker).First(&locked, 501).Error)
				done := make(chan error, 1)
				go func() { _, err := PreConsumeUserSubscription("expires-under-lock", 501, "", 0, 50); done <- err }()
				time.Sleep(2200 * time.Millisecond)
				require.NoError(t, blocker.Commit().Error)
				require.Error(t, <-done)
				expired := getSubscriptionResetSub(t, 501)
				assert.EqualValues(t, 900, expired.AmountUsed)
				assert.Zero(t, expired.QuotaGeneration)
				tx := db.Begin()
				require.NoError(t, tx.Error)
				first, err := subscriptionDBTime(tx)
				require.NoError(t, err)
				time.Sleep(1100 * time.Millisecond)
				later, err := subscriptionDBTime(tx)
				require.NoError(t, err)
				require.Greater(t, later, first)
				require.NoError(t, tx.Rollback().Error)
			}
			// Durable tasks round-trip their original generation without a schema-specific JSON type.
			require.NoError(t, db.AutoMigrate(&Task{}))
			task := &Task{TaskID: "period-task", PrivateData: TaskPrivateData{BillingSource: "subscription", SubscriptionId: 201, SubscriptionGeneration: 1}}
			require.NoError(t, db.Create(task).Error)
			var loaded Task
			require.NoError(t, db.First(&loaded, task.ID).Error)
			assert.EqualValues(t, 1, loaded.PrivateData.SubscriptionGeneration)
			require.NoError(t, db.Delete(task).Error)
			// Serialized concurrent admissions cannot spend the same quota twice.
			require.NoError(t, db.Model(&UserSubscription{}).Where("id IN ?", []int{201, 202}).Updates(map[string]any{"amount_used": 950}).Error)
			var wg sync.WaitGroup
			errs := make([]error, 2)
			for i := range 2 {
				wg.Go(func() { _, errs[i] = PreConsumeUserSubscription("concurrent-"+string(rune('a'+i)), 301, "", 0, 50) })
			}
			wg.Wait()
			require.NoError(t, errs[0])
			require.NoError(t, errs[1])
			assert.EqualValues(t, 1000, getSubscriptionResetSub(t, 201).AmountUsed)
			assert.EqualValues(t, 1000, getSubscriptionResetSub(t, 202).AmountUsed)
			// Failed extra reservation cannot borrow the fresh generation's capacity.
			require.Error(t, ReserveSubscriptionPreConsume("lazy-migrate", 1000))
			assert.EqualValues(t, 25, getSubscriptionResetSub(t, 203).AmountUsed)
			// Request tombstones survive cleanup; replay cannot debit fresh quota.
			require.NoError(t, db.Model(&SubscriptionPreConsumeRecord{}).Where("request_id = ?", "old-request").Update("updated_at", 1).Error)
			removed, err := CleanupSubscriptionPreConsumeRecords(1)
			require.NoError(t, err)
			assert.Zero(t, removed)
			_, err = PreConsumeUserSubscription("old-request", 301, "", 0, 1)
			require.Error(t, err)
			// Concurrent identical reservations debit once without caller retry, even for the last quota.
			require.NoError(t, db.Model(&UserSubscription{}).Where("id = ?", 203).Update("amount_used", 0).Error)
			for round := range 4 {
				reqID := fmt.Sprintf("same-request-%d", round)
				start := make(chan struct{})
				same := make([]*SubscriptionPreConsumeResult, 2)
				sameErr := make([]error, 2)
				for i := range 2 {
					wg.Go(func() {
						<-start
						same[i], sameErr[i] = PreConsumeUserSubscription(reqID, 303, "", 0, 20)
					})
				}
				close(start)
				wg.Wait()
				for i := range 2 {
					require.NoError(t, sameErr[i])
					assert.EqualValues(t, 1, same[i].QuotaGeneration)
					assert.EqualValues(t, 20, same[i].PreConsumed)
				}
			}
			assert.EqualValues(t, 80, getSubscriptionResetSub(t, 203).AmountUsed)
			require.NoError(t, db.Model(&UserSubscription{}).Where("id = ?", 203).Update("amount_used", 980).Error)
			startExact := make(chan struct{})
			exactRes := make([]*SubscriptionPreConsumeResult, 2)
			exactErr := make([]error, 2)
			for i := range 2 {
				wg.Go(func() {
					<-startExact
					exactRes[i], exactErr[i] = PreConsumeUserSubscription("same-request-exact", 303, "", 0, 20)
				})
			}
			close(startExact)
			wg.Wait()
			for i := range 2 {
				require.NoError(t, exactErr[i])
				assert.EqualValues(t, 1, exactRes[i].QuotaGeneration)
				assert.EqualValues(t, 20, exactRes[i].PreConsumed)
			}
			assert.EqualValues(t, 1000, getSubscriptionResetSub(t, 203).AmountUsed)
			_, err = PreConsumeUserSubscription("other-request-exact", 303, "", 0, 1)
			require.Error(t, err)
			// Concurrent worker/lazy reset closes exactly one generation and preserves admitted usage.
			require.NoError(t, db.Model(&UserSubscription{}).Where("id = ?", 203).Updates(map[string]any{"next_reset_time": now - 1, "amount_used": 999}).Error)
			resetErr := make(chan error, 1)
			admitErr := make(chan error, 1)
			go func() { _, err := ResetDueSubscriptions(200); resetErr <- err }()
			go func() { _, err := PreConsumeUserSubscription("reset-race", 303, "", 0, 10); admitErr <- err }()
			require.NoError(t, <-resetErr)
			require.NoError(t, <-admitErr)
			raced := getSubscriptionResetSub(t, 203)
			assert.EqualValues(t, 2, raced.QuotaGeneration)
			assert.EqualValues(t, 10, raced.AmountUsed)
			var unchanged SubscriptionPlan
			require.NoError(t, db.First(&unchanged, plan.Id).Error)
			assert.Equal(t, 12.5, unchanged.PriceAmount)
			require.True(t, db.Migrator().HasIndex(&SubscriptionPreConsumeRecord{}, "RequestId"))
			require.True(t, db.Migrator().HasIndex(&SubscriptionQuotaPeriod{}, "idx_subscription_generation"))
		})
	}
}
