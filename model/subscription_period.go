package model

import (
	"errors"
	"fmt"
	"math"
	"time"
	_ "time/tzdata"

	"gorm.io/gorm"
)

var subscriptionVietnamLocation = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Ho_Chi_Minh")
	if err != nil {
		panic(err)
	}
	return loc
}()

// SubscriptionQuotaPeriod retains accounting for requests admitted before a reset.
type SubscriptionQuotaPeriod struct {
	Id                 int
	UserSubscriptionId int   `gorm:"uniqueIndex:idx_subscription_generation,priority:1"`
	Generation         int64 `gorm:"type:bigint;not null;default:0;uniqueIndex:idx_subscription_generation,priority:2"`
	AmountUsed         int64 `gorm:"type:bigint;not null;default:0"`
	AmountTotal        int64 `gorm:"type:bigint;not null;default:0"`
}

// Read wall-clock database time after the quota row lock, never transaction-start time.
func subscriptionDBTime(tx *gorm.DB) (int64, error) {
	var now int64
	var query string
	switch tx.Dialector.Name() {
	case "postgres":
		query = "SELECT FLOOR(EXTRACT(EPOCH FROM clock_timestamp()))::bigint"
	case "sqlite":
		query = "SELECT strftime('%s','now')"
	default:
		query = "SELECT UNIX_TIMESTAMP()"
	}
	if err := tx.Raw(query).Scan(&now).Error; err != nil {
		return 0, err
	}
	if now <= 0 {
		return 0, errors.New("invalid database time")
	}
	return now, nil
}

func closeSubscriptionPeriodTx(tx *gorm.DB, sub *UserSubscription) error {
	if sub.QuotaGeneration == math.MaxInt64 {
		return errors.New("subscription generation overflow")
	}
	period := SubscriptionQuotaPeriod{UserSubscriptionId: sub.Id, Generation: sub.QuotaGeneration, AmountUsed: sub.AmountUsed, AmountTotal: sub.AmountTotal}
	if err := tx.Create(&period).Error; err != nil {
		return err
	}
	sub.QuotaGeneration++
	sub.AmountUsed = 0
	return nil
}

func migrateDailySubscriptionTx(tx *gorm.DB, sub *UserSubscription, plan *SubscriptionPlan, now int64) (bool, error) {
	if NormalizeResetPeriod(plan.QuotaResetPeriod) != SubscriptionResetDaily || sub.DailyResetVersion != 0 || sub.Status != "active" || sub.EndTime <= now {
		return false, nil
	}
	sub.NextResetTime = calcNextResetTime(time.Unix(now, 0), plan, sub.EndTime)
	sub.DailyResetVersion = 1
	return true, tx.Save(sub).Error
}

// MigrateDailySubscriptionSchedules is restart-safe; migration never grants quota.
func MigrateDailySubscriptionSchedules() error {
	last := 0
	for {
		var subs []UserSubscription
		if err := DB.Where("id > ? AND daily_reset_version = ? AND status = ?", last, 0, "active").Where("plan_id IN (?)", DB.Model(&SubscriptionPlan{}).Select("id").Where("quota_reset_period = ?", SubscriptionResetDaily)).Order("id asc").Limit(200).Find(&subs).Error; err != nil {
			return err
		}
		if len(subs) == 0 {
			return nil
		}
		for _, candidate := range subs {
			last = candidate.Id
			if err := DB.Transaction(func(tx *gorm.DB) error {
				var sub UserSubscription
				if err := lockForUpdate(tx).First(&sub, candidate.Id).Error; err != nil {
					return err
				}
				now, err := subscriptionDBTime(tx)
				if err != nil {
					return err
				}
				var plan SubscriptionPlan
				if err := tx.First(&plan, sub.PlanId).Error; err != nil {
					return err
				}
				_, err = migrateDailySubscriptionTx(tx, &sub, &plan, now)
				return err
			}); err != nil {
				return err
			}
		}
	}
}

func applySubscriptionDeltaTx(tx *gorm.DB, sub *UserSubscription, generation, delta int64) error {
	if generation < 0 || generation > sub.QuotaGeneration {
		return errors.New("invalid subscription generation")
	}
	used, total := sub.AmountUsed, sub.AmountTotal
	var period SubscriptionQuotaPeriod
	if generation != sub.QuotaGeneration {
		if err := lockForUpdate(tx).Where("user_subscription_id = ? AND generation = ?", sub.Id, generation).First(&period).Error; err != nil {
			return err
		}
		used, total = period.AmountUsed, period.AmountTotal
	}
	if delta > 0 && used > math.MaxInt64-delta {
		return errors.New("subscription usage overflow")
	}
	if delta < 0 && delta < -used {
		used = 0
	} else {
		used += delta
	}
	if total > 0 && used > total {
		return fmt.Errorf("subscription used exceeds total, used=%d total=%d", used, total)
	}
	if generation == sub.QuotaGeneration {
		sub.AmountUsed = used
		return tx.Save(sub).Error
	}
	period.AmountUsed = used
	return tx.Save(&period).Error
}

// ReserveSubscriptionPreConsume keeps extra reservations in the original request period.
func ReserveSubscriptionPreConsume(requestId string, delta int64) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var record SubscriptionPreConsumeRecord
		if err := lockForUpdate(tx).Where("request_id = ?", requestId).First(&record).Error; err != nil {
			return err
		}
		if record.Status != "consumed" {
			return errors.New("subscription pre-consume already refunded")
		}
		if delta > 0 && record.PreConsumed > math.MaxInt64-delta {
			return errors.New("subscription reservation overflow")
		}
		if delta < 0 && delta < -record.PreConsumed {
			return errors.New("invalid subscription reservation rollback")
		}
		var sub UserSubscription
		if err := lockForUpdate(tx).First(&sub, record.UserSubscriptionId).Error; err != nil {
			return err
		}
		now, err := subscriptionDBTime(tx)
		if err != nil {
			return err
		}
		var plan SubscriptionPlan
		if err := tx.First(&plan, sub.PlanId).Error; err != nil {
			return err
		}
		if err := maybeResetUserSubscriptionWithPlanTx(tx, &sub, &plan, now); err != nil {
			return err
		}
		if delta > 0 && (sub.Status != "active" || sub.EndTime <= now) {
			return errors.New("no active subscription")
		}
		if err := applySubscriptionDeltaTx(tx, &sub, record.QuotaGeneration, delta); err != nil {
			return err
		}
		record.PreConsumed += delta
		return tx.Save(&record).Error
	})
}
