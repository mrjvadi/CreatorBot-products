package web

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
)

// registerReceipts serves the picture a card payer sent.
func registerReceipts(h *Handler, mux *http.ServeMux, ps payWebStore) {
	receipts, haveReceipts := ext[ReceiptSource](h, ExtReceipts)
	mux.HandleFunc("GET /api/payments/{id}/receipt", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageUsers) {
			return
		}
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		// The store is this instance's own (tenant-scoped): another bot's
		// payment id is simply not found.
		p, err := ps.Payment(r.Context(), id)
		if err != nil {
			h.payError(w, "read receipt", err)
			return
		}
		if p.ReceiptFileID == "" {
			fail(w, http.StatusNotFound, "not found")
			return
		}
		if !haveReceipts {
			fail(w, http.StatusServiceUnavailable, "Receipts are not available here")
			return
		}
		data, err := receipts.Download(r.Context(), p.ReceiptFileID, maxReceiptBytes)
		switch {
		case errors.Is(err, tgfiles.ErrTooLarge):
			fail(w, http.StatusRequestEntityTooLarge, "The receipt file is too large")
			return
		case err != nil:
			h.log.Warn("download receipt", "payment", id, "err", err)
			fail(w, http.StatusBadGateway, "Could not fetch the receipt from Telegram")
			return
		}
		ct := http.DetectContentType(data)
		switch ct {
		case "image/jpeg", "image/png", "image/gif", "image/webp":
			w.Header().Set("Content-Type", ct)
		default: // a PDF or anything else sent "as a file": download it, never render it
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Disposition", `attachment; filename="receipt-`+strconv.FormatInt(id, 10)+`"`)
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	})
}
