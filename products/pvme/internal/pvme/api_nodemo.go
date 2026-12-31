//go:build !demo

package pvme

import "net/http"

// Production build: no demo auth, no simulated routes.
func demoUserID(*http.Request) (int64, bool) { return 0, false }

func registerDemoRoutes(*API, *http.ServeMux) {}
