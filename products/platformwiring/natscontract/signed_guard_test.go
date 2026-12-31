package natscontract

import "testing"

// LAW-NATS-09: refund moves money; an unsigned product-bot publish on
// it must be denied (signed envelope + RequireSigned is the only path).
func TestRefundNotUnsignedPublishable(t *testing.T) {
	id := Identity{InstanceID: "inst-1", Product: "channelpost"}
	if CanPublish(id, "kit.payments.refund") {
		t.Fatal("kit.payments.refund must not be unsigned-publishable")
	}
	if CanPublish(id, "pay.deduct") || CanPublish(id, "svc.v1.wallet.transfer") {
		t.Fatal("money subjects must stay denied for product bots")
	}
	if !CanPublish(id, "kit.payments.check") {
		t.Fatal("read-only check should stay allowed")
	}
}
