//go:build demo

package main

import (
	"fmt"
	"os"

	"github.com/mrjvadi/products/pvme/internal/pvme"
)

func checkDemo(addr string) error {
	if os.Getenv("PVME_BOT_TOKEN") != "" || !loopback(addr) {
		return fmt.Errorf("demo refused: loopback only and no bot token")
	}
	return nil
}

func seedDemo(s *pvme.Store) {
	users := []pvme.User{
		{ID: 101, Name: "سارا محمدی", Username: "sara_m", Lang: "fa", Context: "کانال تبلیغات"},
		{ID: 102, Name: "Ali Rezaei", Username: "ali_r", Lang: "en", Context: "channel ad"},
		{ID: 103, Name: "مریم کریمی", Username: "maryam_k", Lang: "fa", Context: "فروش"},
	}
	for _, u := range users {
		s.UpsertUser(u)
	}
	_, _ = s.CustomerMessage(101, "سلام، برای تبلیغات کانال قیمت می‌خواستم.", "", "", 0)
	_, _ = s.CustomerMessage(101, "اکانتم محدود است و مستقیم نمی‌توانم پیام بدهم.", "", "", 0)
	_, _ = s.OwnerMessage(101, "سلام، حتما. چند پست می‌خواهید؟", "", "", 0)
	_, _ = s.CustomerMessage(102, "Hi, I want to buy an ad post.", "", "", 0)
	_, _ = s.CustomerMessage(103, "سلام، محصول موجود است؟", "photo", "fake-photo-1", 0)
	s.AddLabel(101, "تبلیغات")
	s.SetPin(101, true)
	s.SetNote(101, "مشتری تبلیغات کانال")
}
