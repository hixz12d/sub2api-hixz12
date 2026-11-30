# Payment System Configuration Guide

Sub2API has a built-in payment system that enables user self-service top-up without deploying a separate payment service.

---

## Table of Contents

- [Supported Payment Methods](#supported-payment-methods)
- [Quick Start](#quick-start)
- [System Settings](#system-settings)
- [Provider Configuration](#provider-configuration)
- [Provider Instance Management](#provider-instance-management)
- [Webhook Configuration](#webhook-configuration)
- [Payment Flow](#payment-flow)
- [Migrating from Sub2ApiPay](#migrating-from-sub2apipay)

---

## Supported Payment Methods

| Provider | Payment Methods | Description |
|----------|----------------|-------------|
| **EasyPay** | Alipay, WeChat Pay | Third-party aggregation via EasyPay protocol |
| **Alipay (Direct)** | Desktop QR code, mobile Alipay redirect | Direct integration with Alipay Open Platform, returning desktop QR codes and mobile WAP/app launch links |
| **WeChat Pay (Direct)** | Native QR, H5, MP/JSAPI Pay | Direct integration with WeChat Pay APIv3 with environment-aware routing |
| **Stripe** | Card, Alipay, WeChat Pay, Link, etc. | International payments, multi-currency support |
| **BEpusdt** | USDT (BEP20, TRC20, Polygon, Arbitrum, ERC20, Solana, TON, Aptos, X Layer, Plasma) | Self-hosted non-custodial USDT payment gateway; hosted checkout redirect, async webhook + active order polling fallback, no automatic refunds |

> Alipay/WeChat Pay direct and EasyPay can both exist as backend provider instances, but the frontend always exposes only two visible buttons: `Alipay` and `WeChat Pay`. Admins choose exactly one source for each visible method: direct or EasyPay. Direct channels connect to payment APIs directly with lower fees; EasyPay aggregates through third-party platforms with easier setup.

> **EasyPay Provider Recommendations**: Both options below are third-party aggregators compatible with the EasyPay protocol. Pick based on the funding channel and settlement currency you need:
>
> - **Domestic channel / CNY settlement** — [ZPay](https://z-pay.cn/?uid=23808) (`https://z-pay.cn/?uid=23808`): direct integration with official Alipay / WeChat Pay APIs, fee **1.6%**; funds go straight to the merchant account with **T+1 automatic settlement**. Supports **individual users** (no business license required) with up to 10,000 CNY daily transactions; business-licensed accounts have no limit. Link contains the referral code of [Sub2ApiPay](https://github.com/touwaeriol/sub2apipay) original author [@touwaeriol](https://github.com/touwaeriol) — feel free to remove it.
> - **International channel / USDT or USD settlement** — [Kyren Topup](https://kyrenpay.com/?code=SUB2API) (`https://kyrenpay.com/?code=SUB2API`): a ready-to-launch global payment stack for AI startups with WeChat Pay and Alipay support, local-currency checkout, and USD settlement. Fees: WeChat 2.5%, Alipay 2.5%; Multiple withdrawal methods are available. Withdrawals to overseas company accounts incur a $20 fee, while USDT withdrawals incur a $30 fee plus a 0.4% transaction fee, settled in **USDT or USD**. No qualification review required — sign up and use immediately, making it the lowest barrier to entry. Withdrawal threshold is relatively high, recommended for users **who do not use domestic Chinese payment channels, cannot tolerate Stripe's 6%+ fees, have high transaction volume, and have USD or USDT channels to receive withdrawn funds**. Kyren Topup charges a $200 account opening fee; signing up via this link (which contains Sub2Api author [@Wei-Shaw](https://github.com/Wei-Shaw)'s referral code) **waives the opening fee**. Feel free to remove it if you prefer.
>
> Please evaluate the security, reliability, and compliance of any third-party payment provider on your own — this project does not endorse or guarantee any of them.

---

## Quick Start

1. Go to Admin Dashboard → **Settings** → **Payment Settings** tab
2. Enable **Payment**
3. Configure basic parameters (amount range, timeout, etc.)
4. Add at least one provider instance in **Provider Management**
5. Users can now top up from the frontend

---

## System Settings

Configure the following in Admin Dashboard **Settings → Payment Settings**:

### Basic Settings

| Setting | Description | Default |
|---------|-------------|---------|
| **Enable Payment** | Enable or disable the payment system | Off |
| **Product Name Prefix** | Prefix shown on payment page | - |
| **Product Name Suffix** | Suffix (e.g., "Credits") | - |
| **Minimum Amount** | Minimum single top-up amount | 1 |
| **Maximum Amount** | Maximum single top-up amount (empty = unlimited) | - |
| **Daily Limit** | Per-user daily cumulative limit (empty = unlimited) | - |
| **Order Timeout** | Order timeout in minutes (minimum 1) | 30 |
| **Max Pending Orders** | Maximum concurrent pending orders per user | 3 |
| **Load Balance Strategy** | Strategy for selecting provider instances | Round Robin |

### Frontend Visible Method Routing

The current payment UX keeps the frontend method list unified and does not expose provider brands directly:

- **Alipay**: when enabled, this button must be routed to `Alipay (Direct)`, `EasyPay Alipay`, or `PerPay Alipay`
- **WeChat Pay**: when enabled, this button must be routed to either `WeChat Pay (Direct)` or `EasyPay WeChat`
- **USDT**: when at least one `BEpusdt` instance is enabled, the frontend shows a single standalone `USDT` button. If enabled instances expose multiple networks, users select their preferred network in the same section after choosing `USDT`; if only one network is configured, orders are created directly on the default network
- Each visible method can route to only one source at a time
- If a visible method is enabled without a selected source, the frontend will not expose that method

### Online Checkout Entry & Provider Linkage

Admin Dashboard **Settings → Payment Settings** provides two switches controlling online checkout availability:

- **Online checkout entry**: enabled by default. Turning it off blocks new online payment orders while keeping existing order queries, recovery, and payment webhooks working. External recharge methods are controlled by their own independent switches.
- **Link purchase entry to online providers**: disabled by default. When enabled, online checkout remains open as long as **at least one online payment provider instance** (such as PerPay, BEpusdt, EasyPay, Alipay, WeChat Pay, Stripe, or Airwallex) is enabled, and automatically closes when all online providers are disabled or removed. Manually turning off **Enable Payment** or **Online checkout entry** always takes highest priority.

Linkage evaluates only the enabled state of backend provider instances; it does not probe upstream gateway availability or alter upstream store settings, and closing the entry never cancels or modifies existing orders. After saving settings or toggling provider instances, the active admin session refreshes immediately, other open sessions read the updated state on reload or revisit, and the order creation endpoint always enforces the latest switches.

### Load Balance Strategies

| Strategy | Description |
|----------|-------------|
| **Round Robin** | Distribute orders to instances in rotation |
| **Least Amount** | Prefer instances with the lowest daily cumulative amount |

### Cancel Rate Limiting

Prevents users from repeatedly creating and canceling orders:

| Setting | Description |
|---------|-------------|
| **Enable Limit** | Toggle |
| **Window Mode** | Sliding / Fixed window |
| **Time Window** | Window duration |
| **Window Unit** | Minutes / Hours |
| **Max Cancels** | Maximum cancellations allowed within the window |

### Help Information

| Setting | Description |
|---------|-------------|
| **Help Image** | Customer service QR code or help image (supports upload) |
| **Help Text** | Instructions displayed on the payment page |

---

## Provider Configuration

Each provider type requires different credentials. Select the type when adding a new provider instance in **Provider Management → Add Provider**.

> **Callback URLs are auto-generated**: When adding a provider, the Notify URL and Return URL are automatically constructed from your site domain. You only need to confirm the domain is correct.

### EasyPay

Compatible with any payment service that implements the EasyPay protocol.

| Parameter | Description | Required |
|-----------|-------------|----------|
| **Merchant ID (PID)** | EasyPay merchant ID | Yes |
| **Merchant Key (PKey)** | EasyPay merchant secret key | Yes |
| **API Base URL** | EasyPay API base address | Yes |
| **Alipay Channel ID** | Specify Alipay channel (optional) | No |
| **WeChat Channel ID** | Specify WeChat channel (optional) | No |

### Alipay (Direct)

Direct integration with Alipay Open Platform. Mobile flows return an Alipay WAP/app redirect URL. Desktop flows prefer Face-to-Face Precreate QR payloads; if the merchant has not enabled that product, the provider falls back to Computer Website Pay and also returns the cashier URL so the frontend can render a QR code or open the hosted checkout page directly.

| Parameter | Description | Required |
|-----------|-------------|----------|
| **AppID** | Alipay application AppID | Yes |
| **Private Key** | RSA2 application private key | Yes |
| **Alipay Public Key** | Alipay public key | Yes |

### WeChat Pay (Direct)

Direct integration with WeChat Pay APIv3. Supports Native QR code payment, H5 payment, and MP/JSAPI payment inside the WeChat environment.

| Parameter | Description | Required |
|-----------|-------------|----------|
| **AppID** | WeChat Pay AppID | Yes |
| **Merchant ID (MchID)** | WeChat Pay merchant ID | Yes |
| **Merchant API Private Key** | Merchant API private key (PEM format) | Yes |
| **APIv3 Key** | 32-byte APIv3 key | Yes |
| **WeChat Pay Public Key** | WeChat Pay public key (PEM format) | Yes |
| **WeChat Pay Public Key ID** | WeChat Pay public key ID | Yes |
| **Certificate Serial Number** | Merchant certificate serial number | Yes |

### Stripe

International payment platform supporting multiple payment methods and currencies.

| Parameter | Description | Required |
|-----------|-------------|----------|
| **Secret Key** | Stripe secret key (`sk_live_...` or `sk_test_...`) | Yes |
| **Publishable Key** | Stripe publishable key (`pk_live_...` or `pk_test_...`) | Yes |
| **Webhook Secret** | Stripe Webhook signing secret (`whsec_...`) | Yes |

### BEpusdt (Self-Hosted USDT Gateway)

Native integration with the open-source self-hosted [BEpusdt](https://github.com/v03413/bepusdt) gateway (targeting `v1.24.4`). Receives USDT directly into public Web3 wallet addresses without storing private keys or seed phrases on the server, supporting both balance top-ups and subscription plans. Multiple instances can be load-balanced and automatically filtered by the user's selected network (`trade_type`).

#### BEpusdt Prerequisites

1. Deploy and run a self-hosted BEpusdt service behind a publicly reachable HTTPS domain (e.g., `https://upay.example.com`).
2. In the BEpusdt admin dashboard, add at least one public Web3 receiving wallet address for each network you plan to enable (public addresses only — never place private keys or seed phrases on the server).
3. In BEpusdt system settings, set `api_app_uri` to your public HTTPS checkout origin (e.g., `https://upay.example.com`) so the returned `payment_url` opens correctly.
4. Copy `api_auth_token` from BEpusdt system settings for the `apiToken` field in Sub2API.

#### Configuration Fields

| Parameter | Config Key | Description | Required |
|-----------|------------|-------------|----------|
| **API Base URL** | `apiBase` | Public HTTP(S) origin of your BEpusdt gateway (e.g., `https://upay.example.com`), without path, query string, or trailing slash | Yes |
| **API Auth Token** | `apiToken` | `api_auth_token` from BEpusdt settings, used for request signing and webhook verification (sensitive; stored encrypted, leave empty when editing to keep existing value) | Yes |
| **Default USDT Network** | `tradeType` | Default USDT network used when none is specified (defaults to `usdt.bep20`) | No (default `usdt.bep20`) |
| **Available USDT Networks** | `tradeTypes` | Networks exposed to users on checkout (configured as multi-select chips in admin; stored comma-separated). Leave empty or select only the default network to pay directly on the default network; select multiple networks to let users choose after picking `USDT`. Deduplicated server-side with `tradeType` kept first | No |
| **Payment Currency** | `currency` | Fiat pricing currency, defaults to `CNY`; supports `CNY`, `USD`, `JPY`, `EUR`, and `GBP`. BEpusdt checkout converts the fiat amount to USDT at live rates | No (default `CNY`) |
| **Notify URL** | `notifyUrl` | Auto-generated from your site domain as `https://your-domain.com/api/v1/payment/webhook/bepusdt` | Auto-generated |
| **Return URL** | `returnUrl` | Auto-generated from your site domain as `https://your-domain.com/payment/result` (preserves signed result parameters on same-origin requests) | Auto-generated |

**Supported Networks (`tradeType` / `tradeTypes` values)**:

- `usdt.bep20` (BEP20 / BSC, default), `usdt.trc20` (TRC20 / TRON), `usdt.polygon` (Polygon), `usdt.arbitrum` (Arbitrum), `usdt.erc20` (ERC20 / Ethereum), `usdt.solana` (Solana), `usdt.ton` (TON), `usdt.aptos` (Aptos), `usdt.xlayer` (X Layer), `usdt.plasma` (Plasma)

#### Signing, Safe Cold Start & Refund Notes

- **Signature protocol**: order creation (`POST /api/v1/order/create-transaction`), order cancellation (`POST /api/v1/order/cancel-transaction`), and webhook callbacks use BEpusdt's MD5 signature scheme (omit `signature`, `null`, and empty strings while keeping `0` and `false`; sort keys in ASCII order; join as `k=v&...`; append `apiToken`; compute 32-char lowercase MD5 and verify in constant time).
- **Upstream confirmation & polling fallback**: after verifying a `status == 2` (paid) webhook, Sub2API queries `POST /api/v1/pay/info` to confirm upstream status, `order_id`, fiat amount (tolerance `0.01`), and currency before fulfillment. Both the user waiting view and the background reconciliation job also poll pending BEpusdt orders to recover delayed callbacks.
- **Pending-order config protection**: while pending orders exist on an instance, modifying `apiBase`, `apiToken`, `currency`, `notifyUrl`, or `returnUrl` is blocked to protect in-flight order lookups and webhook verification.
- **Safe cold start**: if your Web3 receiving wallets are not ready yet, you can pre-create the BEpusdt instance in Sub2API while keeping it **disabled**, then enable it once receiving addresses are added in BEpusdt and `api_app_uri` plus public webhook reachability are verified.
- **No automatic refunds**: BEpusdt monitors addresses without custody of private keys, so automatic on-chain refunds are not supported and refund toggles are hidden/disabled in the admin UI. Handle refunds manually from your wallet and reconcile user balances or subscriptions separately.

---

## Provider Instance Management

You can create **multiple instances** of the same provider type for load balancing and risk control:

- **Multi-instance load balancing** — Distribute orders via round-robin or least-amount strategy
- **Independent limits** — Each instance can have its own min/max amount and daily limit
- **Independent toggle** — Enable/disable individual instances without affecting others
- **Refund control** — Enable or disable refunds per instance
- **Payment methods** — Each instance can support a subset of payment methods
- **Ordering** — Drag to reorder instances

### Instance Limit Configuration

Each instance supports these limits:

| Limit | Description |
|-------|-------------|
| **Minimum Amount** | Minimum order amount accepted by this instance |
| **Maximum Amount** | Maximum order amount accepted by this instance |
| **Daily Limit** | Daily cumulative transaction limit for this instance |

> During load balancing, instances that exceed their limits are automatically skipped.

---

## Webhook Configuration

Payment callbacks are essential for the payment system to work correctly.

### Callback URL Format

When adding a provider, the system auto-generates callback URLs from your site domain:

| Provider | Callback Path | Method & Success Response |
|----------|---------------|---------------------------|
| **EasyPay** | `https://your-domain.com/api/v1/payment/webhook/easypay` | `GET` / `POST`, plain text `success` |
| **PerPay** | `https://your-domain.com/api/v1/payment/webhook/perpay` | `POST`, JSON ACK |
| **BEpusdt** | `https://your-domain.com/api/v1/payment/webhook/bepusdt` | `POST`, plain text `ok` |
| **Alipay (Direct)** | `https://your-domain.com/api/v1/payment/webhook/alipay` | `POST`, plain text `success` |
| **WeChat Pay (Direct)** | `https://your-domain.com/api/v1/payment/webhook/wxpay` | `POST`, JSON `{"code":"SUCCESS","message":"成功"}` |
| **Stripe** | `https://your-domain.com/api/v1/payment/webhook/stripe` | `POST`, HTTP `200` |

> Replace `your-domain.com` with your actual domain. For EasyPay / PerPay / BEpusdt / Alipay / WeChat Pay, the callback URL is auto-filled when adding the provider — no manual configuration needed.

### BEpusdt Webhook Notes

- Sub2API automatically includes `notify_url` (`https://your-domain.com/api/v1/payment/webhook/bepusdt`) on every order creation request, so you do not need to hardcode a single callback URL in BEpusdt.
- BEpusdt delivers order updates as `POST` JSON payloads:
  - `status == 2` (paid): fulfilled only after signature verification passes and upstream confirmation via `/api/v1/pay/info` matches status, `order_id`, amount, and currency; responds with HTTP `200` plain text `ok`.
  - `status == 1` (waiting), `3` (expired), or `6` (failed): safely ignored after signature verification passes, returning HTTP `200` plain text `ok`.
  - Signature failures return HTTP `400`; transient upstream confirmation or internal errors return HTTP `503` so BEpusdt retries with backoff.

### Stripe Webhook Setup

1. Log in to [Stripe Dashboard](https://dashboard.stripe.com/)
2. Go to **Developers → Webhooks**
3. Add an endpoint with the callback URL
4. Subscribe to events: `payment_intent.succeeded`, `payment_intent.payment_failed`
5. Copy the generated Webhook Secret (`whsec_...`) to your provider configuration

### Important Notes

- Callback URLs must use **HTTPS** (required by Stripe, strongly recommended for others)
- Ensure your firewall allows callback requests from payment platforms
- The system automatically verifies callback signatures to prevent forgery
- Balance top-up is processed automatically upon successful payment — no manual intervention needed

---

## Payment Flow

```
User selects amount and payment method
       │
       ▼
  Create Order (PENDING)
  ├─ Validate amount range, pending order count, daily limit
  ├─ Load balance to select provider instance
  └─ Call provider to get payment info
       │
       ▼
  User completes payment
  ├─ EasyPay     → QR code / H5 redirect
  ├─ Alipay      → Desktop QR payload (Face-to-Face preferred, Website Pay fallback) / mobile Alipay redirect
  ├─ WeChat Pay  → Desktop Native QR / non-WeChat H5 / in-WeChat JSAPI
  ├─ Stripe      → Payment Element (card/Alipay/WeChat/etc.)
  └─ BEpusdt     → Hosted checkout redirect (on-chain USDT transfer)
       │
       ▼
  Webhook callback verified → Order PAID
       │
       ▼
  Auto top-up to user balance → Order COMPLETED
```

### Order Status Reference

| Status | Description |
|--------|-------------|
| `PENDING` | Waiting for user to complete payment |
| `PAID` | Payment confirmed, awaiting balance credit |
| `COMPLETED` | Balance credited successfully |
| `EXPIRED` | Timed out without payment |
| `CANCELLED` | Cancelled by user |
| `FAILED` | Balance credit failed, admin can retry |
| `REFUND_REQUESTED` | Refund requested |
| `REFUNDING` | Refund in progress |
| `REFUNDED` | Refund completed |

### Timeout and Fallback

- Before marking an order as expired, the background job queries the upstream payment status first
- If the user has actually paid but the callback was delayed, the system will reconcile automatically
- The background job runs every 60 seconds to check for timed-out orders

---

## Migrating from Sub2ApiPay

If you previously used [Sub2ApiPay](https://github.com/touwaeriol/sub2apipay) as an external payment system, you can migrate to the built-in payment system:

### Key Differences

| Aspect | Sub2ApiPay | Built-in Payment |
|--------|-----------|-----------------|
| Deployment | Separate service (Next.js + PostgreSQL) | Built into Sub2API, no extra deployment |
| Payment Methods | EasyPay, Alipay, WeChat, Stripe | Same |
| Configuration | Environment variables + separate admin UI | Unified in Sub2API admin dashboard |
| Top-up Integration | Via Admin API callback | Internal processing, more reliable |
| Subscription Plans | Supported | Not yet (planned) |
| Order Management | Separate admin interface | Integrated in Sub2API admin dashboard |

### Migration Steps

1. Enable payment in Sub2API admin dashboard and configure providers (use the same payment credentials)
2. Update webhook callback URLs to Sub2API's callback endpoints
3. Verify that new orders are processed correctly via built-in payment
4. Decommission the Sub2ApiPay service

> **Note**: Historical order data from Sub2ApiPay will not be automatically migrated. Keep Sub2ApiPay running for a while to access historical records.
