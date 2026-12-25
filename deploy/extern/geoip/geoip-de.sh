#!/bin/sh
# Deutschland-Filter für HTTPS (Port 443) auf dem Kita-Laptop.
#
# Lädt die in Deutschland registrierten IP-Bereiche (IPv4 und IPv6) aus der
# offiziellen Statistik des RIPE NCC und lädt sie in eine eigene
# nftables-Tabelle "inet geoip_de". Neue Verbindungen auf Port 443 kommen nur
# noch aus Deutschland, aus dem lokalen Netz und vom Laptop selbst durch.
# Port 80 bleibt weltweit offen (Let's Encrypt prüft auch aus dem Ausland).
#
# Die Tabelle ist unabhängig von den Docker-Regeln: Caddy läuft im Host-Netz,
# seine Verbindungen laufen über den input-Hook; Docker-Ports (8080) laufen
# über forward und werden nicht berührt.
#
# Aufruf: geoip-de.sh          Liste laden/aktualisieren
#         geoip-de.sh --off    Filter abschalten (Tabelle löschen)
#
# Einstellungen in /etc/default/geoip-de (optional):
#   GEOIP_COUNTRIES="DE"        weitere Länder z. B. "DE AT CH"
#   GEOIP_PORTS="443"           gefilterte TCP-Ports
#   GEOIP_ALLOW_EXTRA=""        zusätzliche IPs/Netze, z. B. "203.0.113.7 2001:db8::/48"
set -eu

SOURCE_URL="https://ftp.ripe.net/pub/stats/ripencc/delegated-ripencc-extended-latest"
STATE_DIR=/var/lib/geoip-de
TABLE=geoip_de
GEOIP_COUNTRIES="DE"
GEOIP_PORTS="443"
GEOIP_ALLOW_EXTRA=""
MIN_V4=1000
MIN_V6=1000
[ -r /etc/default/geoip-de ] && . /etc/default/geoip-de

log() { echo "geoip-de: $*"; }

if [ "${1:-}" = "--off" ]; then
	nft delete table inet "$TABLE" 2>/dev/null && log "Filter abgeschaltet." || log "Filter war nicht aktiv."
	exit 0
fi

mkdir -p "$STATE_DIR"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# 1. Liste holen. Klappt der Download nicht, gilt die zuletzt geladene weiter.
if [ -n "${GEOIP_SOURCE_FILE:-}" ]; then
	cp "$GEOIP_SOURCE_FILE" "$tmp/delegated"
elif ! curl -fsS --retry 3 --max-time 120 -o "$tmp/delegated" "$SOURCE_URL"; then
	if [ -s "$STATE_DIR/geoip-de.nft" ]; then
		log "Download fehlgeschlagen, lade die letzte gespeicherte Liste."
		nft -f "$STATE_DIR/geoip-de.nft"
		exit 0
	fi
	log "Download fehlgeschlagen und keine gespeicherte Liste vorhanden. Filter bleibt aus."
	exit 1
fi

# 2. Bereiche der gewünschten Länder herausziehen.
#    Format: ripencc|DE|ipv4|<start>|<anzahl>|<datum>|<status>|...
#            ripencc|DE|ipv6|<start>|<präfixlänge>|<datum>|<status>|...
: > "$tmp/v4"; : > "$tmp/v6"
awk -F'|' -v cc=" $GEOIP_COUNTRIES " -v out4="$tmp/v4" -v out6="$tmp/v6" '
function ip2n(ip,  p) { split(ip, p, "."); return ((p[1]*256 + p[2])*256 + p[3])*256 + p[4] }
function n2ip(n) { return sprintf("%d.%d.%d.%d", int(n/16777216)%256, int(n/65536)%256, int(n/256)%256, n%256) }
index(cc, " " $2 " ") == 0 { next }
$7 != "allocated" && $7 != "assigned" { next }
$3 == "ipv4" { s = ip2n($4); print $4 "-" n2ip(s + $5 - 1) > out4 }
$3 == "ipv6" { print $4 "/" $5 > out6 }
' "$tmp/delegated"

n4=$(wc -l < "$tmp/v4")
n6=$(wc -l < "$tmp/v6")
if [ "$n4" -lt "$MIN_V4" ] || [ "$n6" -lt "$MIN_V6" ]; then
	log "Liste unplausibel klein ($n4 IPv4, $n6 IPv6). Nichts geändert."
	exit 1
fi

# 3. nftables-Datei bauen und in einem Schritt laden (atomar).
ports=$(echo "$GEOIP_PORTS" | tr ' ' ',')
extra4=""; extra6=""
for e in $GEOIP_ALLOW_EXTRA; do
	case "$e" in
	*:*) extra6="$extra6${extra6:+, }$e" ;;
	*) extra4="$extra4${extra4:+, }$e" ;;
	esac
done
{
	echo "table inet $TABLE"
	echo "delete table inet $TABLE"
	echo "table inet $TABLE {"
	echo "	set allow4 {"
	echo "		type ipv4_addr; flags interval; auto-merge"
	printf '		elements = { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 127.0.0.0/8%s' "${extra4:+, $extra4}"
	sed 's/^/, /' "$tmp/v4" | tr -d '\n'
	echo " }"
	echo "	}"
	echo "	set allow6 {"
	echo "		type ipv6_addr; flags interval; auto-merge"
	printf '		elements = { ::1/128, fc00::/7, fe80::/10%s' "${extra6:+, $extra6}"
	sed 's/^/, /' "$tmp/v6" | tr -d '\n'
	echo " }"
	echo "	}"
	echo "	chain input {"
	echo "		type filter hook input priority -10; policy accept;"
	echo "		iif \"lo\" accept"
	echo "		tcp dport { $ports } ct state new ip saddr != @allow4 counter drop"
	echo "		tcp dport { $ports } ct state new ip6 saddr != @allow6 counter drop"
	echo "	}"
	echo "}"
} > "$tmp/geoip-de.nft"

nft -c -f "$tmp/geoip-de.nft"
nft -f "$tmp/geoip-de.nft"
cp "$tmp/geoip-de.nft" "$STATE_DIR/geoip-de.nft"
log "Filter aktiv für Port(s) $GEOIP_PORTS: $n4 IPv4- und $n6 IPv6-Bereiche ($GEOIP_COUNTRIES)."
