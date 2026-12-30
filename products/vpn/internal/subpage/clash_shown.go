package subpage

import "github.com/mrjvadi/products/vpn/internal/hostline"

// isShown reports whether a proxy is a display line.
func isShown(p []kv) bool {
	server, port := false, false
	for _, f := range p {
		server = server || (f.K == "server" && f.V == hostline.InfoHost)
		port = port || (f.K == "port" && f.V == hostline.InfoPort)
	}
	return server && port
}
