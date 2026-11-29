import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ArrowRight, Crown, Sparkles } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { StatusBadge } from '@/components/status-badge'
import { IconBadge } from '@/components/ui/icon-badge'
import { Progress } from '@/components/ui/progress'
import {
  getPublicPlans,
  getSelfSubscriptionFull,
} from '@/features/subscriptions/api'
import { toIntlLocale } from '@/i18n/languages'
import { formatQuota } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'

import { PanelWrapper } from '../ui/panel-wrapper'

const QUERY_KEY = ['overview-subscriptions'] as const

// The overview shows the customer's own plans at a glance; the full purchase
// flow stays on the wallet page.
export function SubscriptionsPanel() {
  const { t, i18n } = useTranslation()
  const subscriptionsQuery = useQuery({
    queryKey: QUERY_KEY,
    queryFn: async () => {
      const res = requireServerSuccess(await getSelfSubscriptionFull())
      return res.data ?? null
    },
    staleTime: 60_000,
  })
  const plansQuery = useQuery({
    queryKey: ['overview-plans'],
    queryFn: async () => {
      const res = requireServerSuccess(await getPublicPlans())
      return res.data ?? []
    },
    staleTime: 5 * 60_000,
  })

  const planTitles = new Map<number, string>()
  for (const record of plansQuery.data ?? []) {
    if (record?.plan?.id) {
      planTitles.set(record.plan.id, record.plan.title || '')
    }
  }
  const active = subscriptionsQuery.data?.subscriptions ?? []
  const loading = subscriptionsQuery.isLoading || plansQuery.isLoading

  return (
    <PanelWrapper
      title={
        <span className='flex items-center gap-2'>
          <IconBadge tone='warning' size='sm'>
            <Crown />
          </IconBadge>
          {t('Subscriptions')}
        </span>
      }
      description={t('Your active plans and remaining quota')}
      loading={loading}
      empty={active.length === 0}
      emptyMessage={t('No active subscription')}
      height='h-auto'
      headerActions={
        <Link
          to='/wallet'
          className='text-muted-foreground hover:text-foreground inline-flex items-center gap-1 text-xs'
        >
          {t('Manage')}
          <ArrowRight className='size-3' />
        </Link>
      }
    >
      <div className='space-y-2.5'>
        {active.map((record) => {
          const sub = record.subscription
          const total = Number(sub?.amount_total || 0)
          const used = Number(sub?.amount_used || 0)
          const remaining = Math.max(0, total - used)
          const percent = total > 0 ? Math.round((used / total) * 100) : 0
          const endTime = (sub?.end_time || 0) * 1000
          const daysLeft =
            endTime > 0
              ? Math.max(0, Math.ceil((endTime - Date.now()) / 86_400_000))
              : 0
          const title = planTitles.get(sub?.plan_id ?? 0) || t('Subscription')
          return (
            <div key={sub?.id} className='bg-muted/40 rounded-lg border p-3'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <span className='flex items-center gap-1.5 text-sm font-medium'>
                  <Sparkles className='text-primary size-3.5' />
                  {title}
                </span>
                <StatusBadge
                  label={t('{{count}} days remaining', { count: daysLeft })}
                  variant='success'
                  copyable={false}
                />
              </div>
              <div className='text-muted-foreground mt-1.5 flex flex-wrap items-center justify-between gap-2 text-xs'>
                <span>
                  {t('Remaining')} {formatQuota(remaining)} /{' '}
                  {formatQuota(total)}
                </span>
                <span>
                  {t('Used')} {percent}%
                </span>
              </div>
              {total > 0 && <Progress value={percent} className='mt-2 h-1.5' />}
              {sub?.next_reset_time ? (
                <div className='text-muted-foreground/70 mt-1.5 text-xs'>
                  {t('Next reset')}:{' '}
                  {new Date(sub.next_reset_time * 1000).toLocaleString(
                    toIntlLocale(i18n.language)
                  )}
                </div>
              ) : null}
            </div>
          )
        })}
      </div>
    </PanelWrapper>
  )
}
