package middleware

import (
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

// ProxyTrust entscheidet, wessen X-Forwarded-For/-Proto-Header übernommen werden.
// Nur Verbindungen von eingetragenen Reverse-Proxys dürfen die Client-Adresse setzen;
// alle anderen Header werden ignoriert. Sonst könnte jeder Aufrufer eine beliebige IP
// vortäuschen und so z. B. die Login-Bremse pro IP umgehen.
type ProxyTrust struct {
	prefixes []netip.Prefix
}

// NewProxyTrust liest IP-Adressen und CIDR-Netze (z. B. "127.0.0.1", "172.16.0.0/12").
func NewProxyTrust(entries []string) (*ProxyTrust, error) {
	pt := &ProxyTrust{}
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if strings.Contains(e, "/") {
			p, err := netip.ParsePrefix(e)
			if err != nil {
				return nil, fmt.Errorf("trusted_proxies: %q ist kein gültiges Netz: %w", e, err)
			}
			pt.prefixes = append(pt.prefixes, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(e)
		if err != nil {
			return nil, fmt.Errorf("trusted_proxies: %q ist keine gültige IP-Adresse: %w", e, err)
		}
		a = a.Unmap()
		pt.prefixes = append(pt.prefixes, netip.PrefixFrom(a, a.BitLen()))
	}
	return pt, nil
}

// Enabled ist true, wenn mindestens ein Proxy eingetragen ist.
func (pt *ProxyTrust) Enabled() bool {
	return pt != nil && len(pt.prefixes) > 0
}

func (pt *ProxyTrust) trusted(a netip.Addr) bool {
	if pt == nil || !a.IsValid() {
		return false
	}
	a = a.Unmap()
	for _, p := range pt.prefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func remoteAddr(r *http.Request) netip.Addr {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	a, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return netip.Addr{}
	}
	return a.Unmap()
}

// PeerTrusted ist true, wenn die Verbindung direkt von einem eingetragenen Proxy kommt.
func (pt *ProxyTrust) PeerTrusted(r *http.Request) bool {
	return pt.trusted(remoteAddr(r))
}

// ClientIP liefert die Adresse des eigentlichen Clients. X-Forwarded-For wird von rechts
// gelesen: Einträge eingetragener Proxys werden übersprungen, der erste fremde Eintrag zählt.
// So hilft ein vom Client selbst mitgeschickter Header nichts, weil der Proxy die echte
// Adresse rechts anhängt.
func (pt *ProxyTrust) ClientIP(r *http.Request) string {
	peer := remoteAddr(r)
	if !pt.trusted(peer) {
		if peer.IsValid() {
			return peer.String()
		}
		return r.RemoteAddr
	}
	var hops []string
	for _, v := range r.Header.Values("X-Forwarded-For") {
		for _, part := range strings.Split(v, ",") {
			if part = strings.TrimSpace(part); part != "" {
				hops = append(hops, part)
			}
		}
	}
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(hops[i])
		if err != nil {
			break
		}
		a = a.Unmap()
		if pt.trusted(a) {
			continue
		}
		return a.String()
	}
	if len(hops) == 0 {
		if v := strings.TrimSpace(r.Header.Get("X-Real-IP")); v != "" {
			if a, err := netip.ParseAddr(v); err == nil {
				return a.Unmap().String()
			}
		}
	}
	return peer.String()
}

// IsHTTPS ist true bei direkter TLS-Verbindung oder wenn ein eingetragener Proxy
// X-Forwarded-Proto: https meldet.
func (pt *ProxyTrust) IsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return pt.PeerTrusted(r) && strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// RealIP ersetzt chi's RealIP: setzt r.RemoteAddr auf die Client-Adresse, aber nur
// über Header eingetragener Proxys (siehe ClientIP). Rate-Limits und Logs sehen danach
// die echte Adresse.
func RealIP(pt *ProxyTrust) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if pt.PeerTrusted(r) {
				r.RemoteAddr = pt.ClientIP(r)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// LimitBody begrenzt den Anfrage-Body. Multipart-Uploads (Belege, Excel-Import) sind
// ausgenommen; deren Handler setzen eigene Grenzen.
func LimitBody(max int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil && !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
				r.Body = http.MaxBytesReader(w, r.Body, max)
			}
			next.ServeHTTP(w, r)
		})
	}
}
