# Native alert gateway

One isolated gateway process serves one pinned Runner. It holds an APNs
provider certificate and private key. No Apple credential goes to Lazybox
clients or the Runner. This is disabled unless configured and has only
been tested against local fixtures.

| Process | Operator configuration |
| --- | --- |
| Gateway | `PUSH_LISTEN`, `PUSH_TLS_CERT` and `PUSH_TLS_KEY` for its HTTPS listener, `PUSH_RUNNER_KEY` for the base64 Ed25519 public key |
| Gateway | `APNS_CERT` and `APNS_KEY` for provider TLS, `APNS_ENVIRONMENT` (`development` or `production`), `APNS_TOPIC` for the app bundle ID |
| Runner | `LAZYBOX_V2_PUSH_GATEWAY` for the same HTTPS origin as the phone, `LAZYBOX_V2_PUSH_SIGNING_SEED` for an owner-only file containing a dedicated 32-byte Ed25519 seed |
| iPhone | [Provision both targets](../../../../../apps/mobile/README.md#native-alerts-opt-in-pending-hardware-qualification) |

The paired device obtains a signed one-minute ticket from GetPushSettings.
It sends the ticket and APNs token over HTTPS to `/register`, then gives
only the opaque handle and X25519 public key to SetPushSettings. A replacement
token rotates the handle. Registrations and replay protection live in memory.
A restart requires foreground registration again. Run a single instance.
Keep clocks synchronized and exclude request bodies and tokens from logs.

The Runner uses HPKE with X25519, HKDF-SHA256 and AES-128-GCM. It signs the
encrypted envelope, including the device binding, opaque collapse ID and
urgency and an absolute expiry. Deploy matching Runner and gateway versions
together. Missing or expired deadlines and lifetimes over one hour are rejected.
APNs can retain decisions for one hour and reviews for ten minutes. The extension
checks the signed recipient and deadline before showing private text. The gateway verifies it, enforces 120 requests per Runner and 8
deliveries per device per minute, and forwards a mutable alert with generic
fallback text. The service extension checks the signature before decrypting.
APNs invalidation drops only the affected registration. Revoking a pairing
removes it from Runner delivery. Already accepted alerts cannot be recalled.

Run the Go tests in this package and `internal/nativepush` for simulated APNs
headers, token invalidation, replay checks and an encrypted round trip. Live
qualification requires separate authorization.
