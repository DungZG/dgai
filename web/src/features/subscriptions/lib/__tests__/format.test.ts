/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { createInstance } from 'i18next'
import { beforeAll, expect, it } from 'vitest'

import en from '@/i18n/locales/en.json'
import fr from '@/i18n/locales/fr.json'
import ja from '@/i18n/locales/ja.json'
import ru from '@/i18n/locales/ru.json'
import vi from '@/i18n/locales/vi.json'
import zhTW from '@/i18n/locales/zh-TW.json'
import zh from '@/i18n/locales/zh.json'

import { getResetPeriodOptions } from '../../constants'
import { formatPlanQuotaLabel, formatResetPeriod } from '../format'

const dailyResetLabels = [
  ['en', en, 'Daily at 05:00 (Asia/Ho_Chi_Minh)'],
  ['fr', fr, 'Tous les jours à 05:00 (Asia/Ho_Chi_Minh)'],
  ['ja', ja, '毎日05:00（Asia/Ho_Chi_Minh）'],
  ['ru', ru, 'Ежедневно в 05:00 (Asia/Ho_Chi_Minh)'],
  ['vi', vi, 'Hằng ngày lúc 05:00 (Asia/Ho_Chi_Minh)'],
  ['zh', zh, '每天 05:00（Asia/Ho_Chi_Minh）'],
  ['zh-TW', zhTW, '每天 05:00（Asia/Ho_Chi_Minh）'],
] as const

it.each(dailyResetLabels)(
  'describes daily resets at 05:00 Vietnam time in %s',
  async (lng, resource, label) => {
    const localized = createInstance()
    await localized.init({
      lng,
      fallbackLng: false,
      resources: { [lng]: resource },
    })
    expect(
      formatResetPeriod({ quota_reset_period: 'daily' }, localized.t)
    ).toBe(label)
    expect(
      getResetPeriodOptions(localized.t).find(
        (option) => option.value === 'daily'
      )?.label
    ).toBe(label)
  }
)

const i18n = createInstance()

beforeAll(async () => {
  await i18n.init({ lng: 'en', resources: { en } })
})

it.each([
  ['never', 0, 'No Reset'],
  ['weekly', 0, 'Weekly'],
  ['monthly', 0, 'Monthly'],
  ['custom', 86400, 'Every 24 hours'],
  ['custom', 3600, '1 hours'],
] as const)(
  'preserves %s reset descriptions with interval %i',
  (period, seconds, label) => {
    expect(
      formatResetPeriod(
        { quota_reset_period: period, quota_reset_custom_seconds: seconds },
        i18n.t
      )
    ).toBe(label)
  }
)

it.each([
  ['never', 0, 'Total Quota'],
  ['daily', 0, 'Daily quota'],
  ['weekly', 0, 'Quota per period'],
  ['monthly', 0, 'Quota per period'],
  ['custom', 86400, 'Daily quota'],
  ['custom', 3600, 'Quota per period'],
  ['custom', 172800, 'Quota per period'],
] as const)(
  'labels %s with interval %i without promising a different allowance period',
  (period, seconds, label) => {
    expect(
      formatPlanQuotaLabel(
        { quota_reset_period: period, quota_reset_custom_seconds: seconds },
        i18n.t
      )
    ).toBe(label)
  }
)
