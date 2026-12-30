package botcopy

import "github.com/mrjvadi/products/kit/bottext"

// The dead ends of a named link. None of them names the file.
func linkTexts() []bottext.Text {
	return []bottext.Text{
		msg(groupDelivery, "link.off", "لینک خاموش", "لینکی که صاحب ربات خاموش کرده", "⛔️ این لینک غیرفعال شده است."),
		msg(groupDelivery, "link.expired", "لینک منقضی", "مهلت لینک تمام شده", "⌛️ مهلت این لینک تمام شده است."),
		msg(groupDelivery, "link.full", "ظرفیت لینک پر شد", "تعداد افراد مجاز لینک تمام شده", "👥 ظرفیت این لینک تکمیل شده است."),
	}
}
