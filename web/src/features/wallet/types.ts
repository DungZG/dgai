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
// ============================================================================
// Wallet Type Definitions
// ============================================================================

/**
 * Generic API response
 */
export interface ApiResponse<T = unknown> {
  success?: boolean
  message?: string
  data?: T
}

/**
 * Standard API response types
 */
export type TopupInfoResponse = ApiResponse<TopupInfo>
export type RedemptionResponse = ApiResponse<number>
export type AmountResponse = ApiResponse<string>
export type PaymentResponse = ApiResponse<Record<string, unknown>> & {
  url?: string
}
export type StripePaymentResponse = ApiResponse<{ pay_link: string }>
export type AffiliateCodeResponse = ApiResponse<string>
export type AffiliateTransferResponse = ApiResponse

/** One reward event shown in the referral card and the notification bell. */
export interface ReferralEvent {
  id: number
  created_at: number
  content: string
  other?: {
    content_parts?: { key: string; params?: Record<string, unknown> }[]
  }
}

export interface ReferralInfo {
  aff_code: string
  aff_count: number
  aff_quota: number
  aff_history_quota: number
  commission_percent: number
  events: ReferralEvent[]
}

export type ReferralInfoResponse = ApiResponse<ReferralInfo>
export type CreemPaymentResponse = ApiResponse<{ checkout_url: string }>
export type WaffoPaymentResponse = ApiResponse<
  { payment_url?: string } | string
>
export type WaffoPancakePaymentResponse = ApiResponse<
  | {
      checkout_url?: string
      session_id?: string
      expires_at?: number | string
      order_id?: string
      // Self-service session token + expiry — surfaced by the backend so
      // future flows (refund / cancel from new-api's own UI) can use them
      // without re-issuing checkout. Not consumed by the current handler.
      token?: string
      token_expires_at?: number | string
    }
  | string
>

/**
 * Creem product configuration
 */
export interface CreemProduct {
  /** Product display name */
  name: string
  /** Creem product ID */
  productId: string
  /** Product price */
  price: number
  /** Quota amount to credit */
  quota: number
  /** Currency (USD or EUR) */
  currency: 'USD' | 'EUR'
}

/**
 * Creem payment request
 */
export interface CreemPaymentRequest {
  /** Creem product ID */
  product_id: string
  /** Payment method identifier */
  payment_method: 'creem'
}

/**
 * Payment method configuration
 */
export interface PaymentMethod {
  /** Display name of payment method */
  name: string
  /** Payment method type identifier */
  type: string
  /** Legacy optional color for UI display */
  color?: string
  /** Minimum topup amount for this payment method */
  min_topup?: number
  /** Optional react-icons component name or safe icon URL */
  icon?: string
}

/**
 * Waffo payment method configuration
 */
export interface WaffoPayMethod {
  /** Display name of payment method */
  name: string
  /** Optional icon path */
  icon?: string
  /** Waffo pay method type */
  payMethodType?: string
  /** Waffo pay method name */
  payMethodName?: string
}

/**
 * Topup configuration information
 */
export interface TopupInfo {
  /** VietQR bank transfer is enabled */
  enable_vietqr_topup?: boolean
  vietqr_bank_code?: string
  vietqr_bank_account?: string
  vietqr_account_name?: string
  /** Whether online topup is enabled */
  enable_online_topup: boolean
  /** Whether Stripe topup is enabled */
  enable_stripe_topup: boolean
  /** Available payment methods */
  pay_methods: PaymentMethod[]
  /** Minimum topup amount for online topup */
  min_topup: number
  /** Minimum topup amount for Stripe */
  stripe_min_topup: number
  /** Preset amount options */
  amount_options: number[]
  /** Discount rates by amount */
  discount: Record<number, number>
  /** Bonus percentages keyed by minimum base quota USD. */
  topup_bonus_tiers?: { min_amount_usd: number; percent: number }[]
  quota_per_unit?: number
  quota_display_type?: string
  /** Optional topup link for purchasing codes */
  topup_link?: string
  /** Whether Creem topup is enabled */
  enable_creem_topup?: boolean
  /** Available Creem products */
  creem_products?: CreemProduct[]
  /** Whether Waffo topup is enabled */
  enable_waffo_topup?: boolean
  /** Available Waffo payment methods */
  waffo_pay_methods?: WaffoPayMethod[]
  /** Minimum topup amount for Waffo */
  waffo_min_topup?: number
  /** Whether Waffo Pancake topup is enabled */
  enable_waffo_pancake_topup?: boolean
  /** Minimum topup amount for Waffo Pancake */
  waffo_pancake_min_topup?: number
  /** Whether Cryptomus crypto top-up is enabled and fully configured */
  enable_crypto_topup?: boolean
  /** Networks a customer may choose at checkout */
  crypto_networks?: string[]
  /** Coin/network pairs a customer may buy */
  crypto_currencies?: { currency: string; network: string }[]
  /** Coin bought through Cryptomus, e.g. USDT */
  crypto_currency?: string
  /** Crypto invoice floor in USD */
  crypto_min_topup?: number
  /** Crypto invoice ceiling in USD */
  crypto_max_topup?: number
  /** Display-unit conversion rate used by the backend for crypto invoices. */
  crypto_usd_rate?: number
  /** Whether redemption code usage is enabled */
  enable_redemption?: boolean
  /** Whether compliance confirmation has been completed */
  payment_compliance_confirmed?: boolean
  /** Current compliance terms version */
  payment_compliance_terms_version?: string
}

/**
 * Preset amount option with optional discount
 */
export interface PresetAmount {
  /** Preset amount value */
  value: number
  /** Optional discount rate (0-1) */
  discount?: number
}

/**
 * Redemption code request
 */
export interface RedemptionRequest {
  /** Redemption code key */
  key: string
}

/**
 * Payment request parameters
 */
/**
 * VietQR transfer details returned when a top-up order is created.
 */
export interface VietQRPaymentDetails {
  trade_no: string
  amount: number
  pay_money: number
  memo: string
  vnd_amount: number
  vnd_rate: number
  qr_image_url: string
  /** Raw VietQR payload from VietQR's own generate API; empty when the QR came
   *  from the image service instead. */
  qr_content?: string
  bank_code: string
  bank_account: string
  account_name: string
  expires_at: number
}

export type VietQRPaymentResponse = ApiResponse<VietQRPaymentDetails>

/** 'failed' arrives when the provider rejects the payment. */
export type CryptomusOrderStatus = 'pending' | 'success' | 'expired' | 'failed'

/**
 * Order view shared by the create and the status endpoints. The invoice is
 * always USD; `status` mirrors the gateway order the provider settles.
 */
export interface CryptomusOrder {
  trade_no: string
  status: CryptomusOrderStatus
  provider_status: string
  checkout_url?: string
  /** Decimal string, e.g. "10.43" */
  amount_usd: string | number
  currency: string
  network: string
  base_quota: number
  bonus_quota: number
  expires_at: number
  needs_review: boolean
}

export type CryptomusPaymentResponse = ApiResponse<CryptomusOrder>
export type CryptomusOrderResponse = ApiResponse<CryptomusOrder>

/** Amount stays in the wallet display unit, like every other topup method. */
export interface CryptomusPaymentRequest {
  amount: number
  /** Coin the customer pays with, e.g. USDT or BNB. */
  currency?: string
  /** Chain the customer pays on; omitted when only one pair is configured. */
  network?: string
}

export interface PaymentRequest {
  /** Topup amount */
  amount: number
  /** Payment method identifier */
  payment_method: string
}

/**
 * Waffo payment request parameters
 */
export interface WaffoPaymentRequest {
  /** Topup amount */
  amount: number
  /** Optional server-side Waffo payment method index */
  pay_method_index?: number
}

/**
 * Waffo Pancake payment request parameters
 */
export interface WaffoPancakePaymentRequest {
  /** Topup amount */
  amount: number
}

/**
 * Amount calculation request
 */
export interface AmountRequest {
  /** Topup amount to calculate */
  amount: number
}

/**
 * Affiliate quota transfer request
 */
export interface AffiliateTransferRequest {
  /** Quota amount to transfer */
  quota: number
}

/**
 * User wallet data
 */
export interface UserWalletData {
  /** User ID */
  id: number
  /** Username */
  username: string
  /** Current quota balance */
  quota: number
  /** Total used quota */
  used_quota: number
  /** Total request count */
  request_count: number
  /** Affiliate quota (pending rewards) */
  aff_quota: number
  /** Total affiliate quota earned (historical) */
  aff_history_quota: number
  /** Number of successful affiliate invites */
  aff_count: number
  /** User group */
  group: string
}

/**
 * Topup record status
 */
export type TopupStatus = 'success' | 'pending' | 'expired' | 'failed'

/**
 * Topup billing record
 */
export interface TopupRecord {
  /** Record ID */
  id: number
  /** User ID */
  user_id: number
  /** Topup amount (quota) */
  amount: number
  /** Payment amount (actual money paid) */
  money: number
  /** Trade/order number */
  trade_no: string
  /** Payment method type */
  payment_method: string
  /** Creation timestamp */
  create_time: number
  /** Completion timestamp */
  complete_time?: number
  /** Payment status */
  status: TopupStatus
}

/**
 * Billing history response
 */
export interface BillingHistoryResponse {
  items: TopupRecord[]
  total: number
}

/**
 * Complete order request (admin only)
 */
export interface CompleteOrderRequest {
  trade_no: string
}
