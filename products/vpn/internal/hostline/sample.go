package hostline

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
)

// Sample is what an inbound's own link looks like, with made-up credentials:
// the preview of a host is made from it.
func Sample(in Inbound, address string) string {
	protocol, network, security, port := in.Protocol, in.Network, in.Security, in.Port
	if port <= 0 {
		port = 443
	}
	if network == "" {
		network = "tcp"
	}
	switch family(protocol) {
	case "vmess":
		return vmessSample(address, port, network, security)
	case "shadowsocks":
		return "ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:password")) + "@" + net.JoinHostPort(address, strconv.Itoa(port)) + "#sample"
	}
	return uriSample(family(protocol), net.JoinHostPort(address, strconv.Itoa(port)), network, security, in.Path)
}

// sampleID is the made-up credential of a sample line.
const sampleID = "00000000-0000-4000-8000-000000000000"

func vmessSample(address string, port int, network, security string) string {
	tls := ""
	if security == "tls" {
		tls = "tls"
	}
	raw, err := json.Marshal(map[string]any{"v": "2", "ps": "sample", "add": address, "port": strconv.Itoa(port), "id": sampleID, "net": network, "tls": tls})
	if err != nil {
		return ""
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(raw)
}

func uriSample(scheme, hostport, network, security, path string) string {
	if scheme != "trojan" && scheme != "hysteria2" {
		scheme = "vless"
	}
	u := url.URL{Scheme: scheme, User: url.User(sampleID), Host: hostport, Fragment: "sample"}
	q := url.Values{}
	if scheme != "hysteria2" {
		q.Set("type", network)
	}
	if path != "" {
		key := "path"
		if network == "grpc" {
			key = "serviceName"
		}
		q.Set(key, path)
	}
	if security != "" && security != "none" {
		q.Set("security", security)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Describe is what an app shows of a line: its name and where it connects.
func Describe(line string) (name, address string, port int) {
	l, ok := parse(line)
	if !ok {
		return "", "", 0
	}
	return l.name(), l.address(), l.port()
}
