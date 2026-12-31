// Package bus documents the NATS boundary. In production the bot
// asks the central archive and botpay over these subjects with a
// per-instance identity; it never reads another service's database.
package bus

const (
	SubjectSearch  = "svc.v1.music.search"
	SubjectTrack   = "svc.v1.music.track.get"
	SubjectDeliver = "svc.v1.music.deliver"
	SubjectChart   = "svc.v1.music.chart"
	SubjectPlan    = "svc.v1.botpay.plan.get" // plan/quota source of truth
	EventDelivered = "evt.v1.music.delivered"
	SubjectSTT     = "svc.v1.stt.transcribe" // central TinyASR fa service; per-instance quota; not connected until baseprog auth/quota P0s close
)
