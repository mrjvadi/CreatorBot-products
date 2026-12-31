package pvme

// Shared-files contract (LAW-BOTADMIN-01 + LAW-PAY-01, owner
// 2026-12-31): for everything, not only payment, every bot uses the
// shared platform files (kit, kit/payments, botpay/wallet, webkit,
// cache gateway, daftar, wiring). If a shared file does not exist,
// build it once shared for the whole platform and all bots; only the
// bot-specific part lives inside the bot, so code stays fewer and
// optimal. PVME never writes own copies or duplicated code for any
// shared capability. This file is only the shared contract surface:
// entitlement is asked from botpay, purchase opened through
// kit/payments. No money state lives in this bot.

const (
	SubjectBotpayPlanGet   = "botpay.plan.get"
	SubjectKitPaymentsOpen = "kit.payments.open"
)

// EntitlementChecker is implemented by the shared platform wiring
// (botpay), never by PVME itself. Fail-closed: error or inactive
// means no paid feature.
type EntitlementChecker interface {
	PlanActive(instanceID string) (bool, error)
}

// PaidFeatureAllowed fails closed without shared botpay wiring.
func PaidFeatureAllowed(checker EntitlementChecker, instanceID string) bool {
	if checker == nil || instanceID == "" {
		return false
	}
	ok, err := checker.PlanActive(instanceID)
	return err == nil && ok
}
