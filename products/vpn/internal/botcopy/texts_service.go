package botcopy

import "github.com/mrjvadi/products/kit/bottext"

func serviceTexts() []bottext.Text {
	return []bottext.Text{
		filed(groupService, "service.none"),
		filed(groupService, "service.list"),
		filed(groupService, "service.card", serviceVars()...),
		filed(groupService, "service.ask_volume"),
		filed(groupService, "service.ask_days"),
		filed(groupService, "service.ask_location"),
		filed(groupService, "service.no_location"),
		filed(groupService, "service.not_sold"),
		filed(groupService, "service.ended"),
		filed(groupService, "service.no_capacity"),
		filed(groupService, "service.bad_amount"),
	}
}

func connectTexts() []bottext.Text {
	link := code("link", LinkMax)
	headed := func(key string) bottext.Text {
		t := filed(groupConnect, key)
		t.Max = 200
		return t
	}
	done := func(key string) bottext.Text { return filed(groupConnect, key, serviceVars()...) }
	return []bottext.Text{
		done("done.buy"), done("done.renew"), done("done.volume"), done("done.days"), done("done.move"), done("done.trial"),
		require(filed(groupConnect, "connect.link", link), "link"),
		filed(groupConnect, "connect.link_next"),
		filed(groupConnect, "connect.config_one"),
		filed(groupConnect, "connect.configs", number("count")),
		filed(groupConnect, "connect.qr_hint"),
		naming(filed(groupConnect, "connect.on_request"), "svc.connect"),
		require(filed(groupConnect, "connect.last_resort", link), "link"),
		naming(filed(groupConnect, "connect.none"), "svc.connect"),
		headed("links.header"),
		headed("links.extra"),
		filed(groupConnect, "qr.config", number("number")),
	}
}

func noticeTexts() []bottext.Text {
	vars := serviceVars()
	percent := words("percent", 16)
	notice := func(key string, more ...bottext.Var) bottext.Text {
		return filed(groupNotice, key, append(append([]bottext.Var(nil), vars...), more...)...)
	}
	return []bottext.Text{
		notice("remind.expiry"),
		notice("remind.volume", percent),
		notice("notice.trial_over"),
		notice("notice.expired_grace", words("grace", 64)),
		notice("notice.expired"),
		notice("notice.removed"),
	}
}
