package api

import (
	"net/http"

	apimw "nfc-time-tracking-server/internal/api/middleware"
)

// contentSecurityPolicy erlaubt nur eigene Skripte und Daten. Inline-Styles bleiben erlaubt
// (Vue-Bindings, Komponentenbibliothek), Bilder auch als data:/blob: (QR-Code, Belegvorschau),
// eingebettete Frames nur als blob: (PDF-Belege). Eingebettet werden darf die App nirgends.
const contentSecurityPolicy = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob:; " +
	"font-src 'self' data:; " +
	"connect-src 'self'; " +
	"frame-src 'self' blob:; " +
	"worker-src 'self' blob:; " +
	"object-src 'none'; " +
	"base-uri 'self'; " +
	"form-action 'self'; " +
	"frame-ancestors 'none'"

// WithSecurityHeaders setzt Schutz-Header für alle Antworten (Oberfläche und API).
// HSTS nur bei HTTPS (direkt oder über einen eingetragenen Proxy), damit ein Zugriff
// im LAN per http:// nicht blockiert wird.
func WithSecurityHeaders(next http.Handler, pt *apimw.ProxyTrust) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if pt.IsHTTPS(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
