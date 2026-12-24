# Zeiterfassung sicher von außen erreichbar machen

Diese Anleitung macht die Zeiterfassung vom Kita-Laptop aus im Internet erreichbar, damit Mitarbeitende ihre Stunden, ihren Urlaub und den Dienstplan auch zu Hause auf dem Handy sehen. Die fertige Konfiguration liegt in [`deploy/extern/`](../deploy/extern/).

Für die Mitarbeitenden gibt es ein eigenes Blatt: [Anmeldung mit Passkey](anmeldung-mitarbeitende.md).

## Überblick

```
Internet ──► Fritzbox (TCP 80 + 443) ──► Kita-Laptop
                                          └─ Caddy (HTTPS, Let's Encrypt) + CrowdSec
                                               ├─ zeit.example.de  ──► Zeiterfassung
                                               └─ login.example.de ──► Pocket ID (Passkeys)

Kita-Netz ──► http://<Laptop-IP>:8080 ──► Zeiterfassung (wie bisher)
```

| Baustein | Aufgabe |
| --- | --- |
| **Caddy** | Holt und erneuert das HTTPS-Zertifikat von Let's Encrypt automatisch. Leitet Anfragen an App und Pocket ID weiter. Sperrt von außen alles, was nur im Kita-Netz gebraucht wird. |
| **Pocket ID** | Anmeldung mit Passkey (Fingerabdruck, Gesicht oder Displaysperre des Handys), ohne Passwort. Die App kennt Pocket ID über SSO (OpenID Connect), siehe [sso.md](sso.md). Später auch für Nextcloud nutzbar. |
| **CrowdSec** | Erkennt Angriffe in den Zugriffslogs (z. B. Durchprobieren, Suche nach Lücken) und sperrt die IP. Lädt außerdem eine Liste bekannter Angreifer-IPs und blockt Angriffe auf bekannte Lücken (AppSec). Behebt keine Fehler in der App selbst. |

**Von außen geht:** Anmeldung über Pocket ID, danach die ganze App mit den Rechten des Kontos.

**Von außen gesperrt** (nur im Kita-Netz über `http://<Laptop-IP>:8080`):
- Anmeldung mit Benutzername und Passwort (auch Leitung, Superadmin und Gruppenaccounts). Von außen erscheint die Meldung „Anmeldung mit Passwort ist nur im Kita-Netz möglich“.
- Die Schnittstelle für Stempelgeräte und Android-App (`/api/v1/device/…`).
- Die Ersteinrichtung von Pocket ID.

> **Hinweis zur Fritzbox:** Eine Fritzbox ohne Sicherheitsupdates sollte bald ersetzt werden, gerade wenn Ports freigegeben sind. Die Freigabe betrifft nur Port 80 und 443 des Laptops; die Fritzbox selbst darf **keinen** Fernzugang (MyFRITZ!-Fernzugriff auf die Oberfläche, Port 443/8443 der Box) haben.

## Voraussetzungen

- **Linux** auf dem Laptop mit **Docker Engine** und Compose-Plugin (`docker compose version` ≥ 2.20). Docker Desktop (Windows/Mac) geht nicht: Dort kommen die echten IP-Adressen der Besucher nicht an, dann funktionieren weder CrowdSec noch die Sperren fürs Kita-Netz.
- Der Laptop läuft durchgehend (kein Standby, Deckel zu ohne Ruhezustand) und hat in der Fritzbox immer dieselbe IPv4-Adresse.
- Eine eigene Domain, bei der ihr zwei Subdomains anlegen könnt, z. B. `zeit.example.de` und `login.example.de`. Eine DNS-API braucht ihr nicht.
- Ein Internetanschluss, der von außen erreichbar ist (nächster Abschnitt).

## 1. Internetanschluss prüfen

In der Fritzbox unter **Internet → Online-Monitor** nachsehen:

- **Eine IPv4-Adresse wird angezeigt** (nicht 100.64.x.x bis 100.127.x.x und kein Hinweis „DS-Lite“): Alles gut. Ist die Adresse fest (beim Provider gebucht), könnt ihr sie direkt eintragen, sonst wechselt sie und ihr braucht DynDNS (Schritt 2).
- **„DS-Lite“ oder eine 100.64.x.x-Adresse:** Von außen ist nur **IPv6** erreichbar. Das reicht für die meisten Handys (Telekom, Vodafone und O2 vergeben IPv6) und viele Heimnetze, aber nicht für alle. Wer kein IPv6 hat, kommt dann nicht dran. Viele Provider stellen auf Nachfrage auf echtes Dual-Stack um, oft kostenlos.

## 2. DNS-Einträge anlegen

**Feste IPv4-Adresse:** Bei eurem DNS-Anbieter für beide Subdomains einen **A-Eintrag** auf die IPv4-Adresse anlegen. Für IPv6 zusätzlich einen **AAAA-Eintrag** auf die IPv6-Adresse **des Laptops** (nicht der Fritzbox; steht in der Fritzbox unter **Heimnetz → Netzwerk → Laptop → IPv6-Adressen**, die mit „Global“ und ohne Ablaufzeit).

**Wechselnde Adresse (Normalfall):** Die Subdomains zeigen per **CNAME** auf einen DynDNS-Namen, der sich selbst aktualisiert. Am einfachsten über MyFRITZ!:

1. **Internet → MyFRITZ!-Konto**: Fritzbox bei MyFRITZ! anmelden (falls noch nicht geschehen).
2. Nach den Portfreigaben aus Schritt 3 zeigt die Fritzbox unter **Internet → Freigaben → Portfreigaben** beim Laptop eine **MyFRITZ!-Adresse** wie `laptop.abc123xyz.myfritz.net`. Sie enthält die aktuelle IPv4-Adresse des Anschlusses und die IPv6-Adresse des Laptops.
3. Bei eurem DNS-Anbieter anlegen:
   - `zeit` → **CNAME** → `laptop.abc123xyz.myfritz.net`
   - `login` → **CNAME** → `laptop.abc123xyz.myfritz.net`

Als Alternative zu MyFRITZ! geht jeder andere DynDNS-Dienst (z. B. DuckDNS), den die Fritzbox unter **Internet → Freigaben → DynDNS** aktualisiert.

Prüfen (dauert je nach Anbieter einige Minuten bis Stunden): `nslookup zeit.example.de` zeigt die Adresse des Anschlusses.

## 3. Ports in der Fritzbox freigeben

1. **Heimnetz → Netzwerk →** Laptop bearbeiten → **„Diesem Netzwerkgerät immer die gleiche IPv4-Adresse zuweisen“** einschalten.
2. **Internet → Freigaben → Portfreigaben → Gerät für Freigaben hinzufügen →** Laptop auswählen.
3. **Neue Freigabe → Portfreigabe**, Anwendung „Andere Anwendung“:
   - Bezeichnung `HTTP`, Protokoll **TCP**, Port **80** an Gerät, bis Port 80, Port extern 80.
   - Bezeichnung `HTTPS`, Protokoll **TCP**, Port **443** an Gerät, bis Port 443, Port extern 443.
   - **„Freigabe aktivieren für IPv4“** und **„für IPv6“** ankreuzen (bei DS-Lite nur IPv6).
4. **Nicht** freigeben: Port 8080. Er bleibt im Kita-Netz.

Port 80 braucht Caddy für Let's Encrypt und um `http://` auf `https://` umzuleiten.

## 4. Konfiguration auf dem Laptop

### 4.1 Bestehende Daten sichern und Volumes finden

Die neue Konfiguration übernimmt die bestehenden Daten der Zeiterfassung. Zuerst die Namen der Docker-Volumes herausfinden:

```bash
docker volume ls | grep nfc
# z. B.  local  nfc-time-tracking-server_nfc-data
#        local  nfc-time-tracking-server_nfc-backup
```

Datenbank sichern, bevor etwas umgestellt wird (Name anpassen):

```bash
docker run --rm -v nfc-time-tracking-server_nfc-data:/data -v "$PWD":/out alpine \
  tar czf /out/nfc-data-$(date +%F).tar.gz -C /data .
```

### 4.2 Dateien kopieren und `.env` ausfüllen

```bash
sudo mkdir -p /opt/zeiterfassung
sudo cp -r deploy/extern/. /opt/zeiterfassung/
cd /opt/zeiterfassung
sudo cp .env.example .env
sudo chmod 600 .env
```

In `.env` eintragen:

| Variable | Inhalt |
| --- | --- |
| `APP_DOMAIN`, `AUTH_DOMAIN` | eure beiden Subdomains |
| `ACME_EMAIL` | E-Mail für Hinweise von Let's Encrypt |
| `NFC_DATA_VOLUME`, `NFC_BACKUP_VOLUME` | die Volume-Namen aus 4.1 |
| `POCKET_ID_ENCRYPTION_KEY` | Ausgabe von `openssl rand -base64 32` |
| `CROWDSEC_BOUNCER_KEY` | Ausgabe von `openssl rand -hex 32` |

Den `POCKET_ID_ENCRYPTION_KEY` zusätzlich sicher aufbewahren (z. B. im Passwortmanager). Ohne ihn lässt sich eine Sicherung von Pocket ID nicht mehr öffnen.

### 4.3 Alte Installation stoppen und neue starten

```bash
# im Ordner der bisherigen docker-compose.yml (Volumes bleiben erhalten):
docker compose down

# dann:
cd /opt/zeiterfassung
docker compose up -d --build
docker compose ps
```

Die Volumes sind als `external` eingetragen. Stimmt ein Name nicht, bricht Docker mit einer Fehlermeldung ab, statt leere Volumes anzulegen.

Kurz prüfen:
- Im Kita-Netz: `http://<Laptop-IP>:8080` zeigt die App wie bisher, Stempelgeräte laufen weiter.
- `docker compose logs caddy | grep -i certificate` zeigt „certificate obtained successfully“ für beide Domains.

## 5. Pocket ID einrichten

### 5.1 Erstes Admin-Konto (nur aus dem Kita-Netz)

Die Ersteinrichtung ist von außen gesperrt. Am zuverlässigsten macht ihr sie am Laptop selbst: Die Domains in `/etc/hosts` vorübergehend auf den Laptop zeigen lassen, dann zählt der Zugriff sicher als „Kita-Netz“:

```bash
echo "127.0.0.1 zeit.example.de login.example.de" | sudo tee -a /etc/hosts
```

1. Im Browser des Laptops `https://login.example.de/signup/setup` öffnen.
2. Admin-Konto anlegen (z. B. für die Leitung) und einen **Passkey** hinzufügen. Am besten gleich einen zweiten Passkey (zweites Gerät oder USB-Sicherheitsschlüssel), falls ein Gerät verloren geht.
3. Danach den Eintrag in `/etc/hosts` wieder entfernen.

### 5.2 Einstellungen

Unter **Einstellungen → Anwendung** (Bezeichnungen können je nach Version leicht abweichen):

- **Name** z. B. „Kita Lilliput Anmeldung“, eigenes Logo nach Wunsch.
- **Registrierung:** „Nur Admins“ (Standard) lassen. Niemand kann sich selbst ein Konto anlegen.
- **E-Mail erforderlich:** ausschalten, wenn nicht alle Mitarbeitenden eine E-Mail-Adresse hinterlegen sollen.
- **Anmeldung mit einem anderen Gerät:** eingeschaltet lassen (Standard), siehe Abschnitt 7.
- **Anmeldecodes per E-Mail:** aus lassen. Sie bräuchten einen Mailserver, und wer das Postfach lesen kann, kommt in die App.

### 5.3 Zeiterfassung als Client anlegen

**OIDC-Clients → Client hinzufügen:**

- Name: `Zeiterfassung`
- Callback-URLs: `https://zeit.example.de/api/v1/auth/oidc/callback`
- Logout-Callback-URLs: `https://zeit.example.de/login`
- **PKCE** einschalten, „Öffentlicher Client“ aus lassen.
- Signatur-Algorithmus auf Standard lassen (RS256).

Nach dem Speichern **Client-ID** und **Client-Geheimnis** kopieren (das Geheimnis wird nur einmal angezeigt) und in `.env` eintragen:

```
NFC_OIDC_ENABLED=true
NFC_OIDC_CLIENT_ID=…
NFC_OIDC_CLIENT_SECRET=…
```

Dann `docker compose up -d`. Im Log der App steht danach `SSO (OIDC) aktiv`.

## 6. Mitarbeitende anlegen

Die App verknüpft ein Pocket-ID-Konto beim ersten Login über den **Benutzernamen** (Groß-/Kleinschreibung egal). Er muss in Pocket ID genauso lauten wie in der Zeiterfassung. Konten werden nicht automatisch angelegt.

Für jede Person:

1. In Pocket ID **Benutzer → Benutzer hinzufügen**: Vorname, Nachname, **Benutzername wie in der Zeiterfassung**, E-Mail optional.
2. Beim Benutzer **⋯ → Anmeldecode** erzeugen. Pocket ID zeigt einen Code und einen Link mit Ablaufzeit.
3. Link bzw. Code der Person geben (persönlich, per Messenger oder ausgedruckt mit dem [Blatt für Mitarbeitende](anmeldung-mitarbeitende.md)).
4. Die Person öffnet den Link **auf ihrem Handy** und legt dort einen Passkey an.
5. Danach in der Zeiterfassung auf **„Mit Kita-Konto anmelden“** tippen. Beim ersten Mal wird das Konto verknüpft; in der Benutzerverwaltung steht dann „SSO: verknüpft“.

Wer nur bestimmte Apps nutzen soll, bekommt in Pocket ID eine Benutzergruppe; am Client lässt sich dann einstellen, dass nur diese Gruppe sich anmelden darf.

## 7. Anmelden auf anderen Geräten

Ein Passkey liegt auf dem Gerät, auf dem er angelegt wurde. Für ein zweites Gerät (z. B. Laptop zu Hause) gibt es mehrere Wege:

1. **Synchronisierter Passkey:** Passkeys auf iPhone (iCloud-Schlüsselbund) und Android (Google Passwortmanager) werden mit dem Konto synchronisiert. Ist am Laptop dasselbe Apple- oder Google-Konto angemeldet (z. B. in Chrome), ist der Passkey dort schon da.
2. **„Anderes Gerät verwenden“ (Pocket ID, ohne Bluetooth):** Auf der Anmeldeseite des neuen Geräts unter „Andere Anmeldemöglichkeiten“ → **„Anderes Gerät verwenden“**. Pocket ID zeigt eine Adresse, einen Code und einen QR-Code. Am Handy den QR-Code scannen (oder die Adresse öffnen und den Code eingeben), dort mit Passkey anmelden und **„Anmeldung genehmigen“**. Das läuft über das Internet, Bluetooth ist nicht nötig. Auf einem eigenen Gerät kann man danach in Pocket ID unter „Mein Konto“ einen weiteren Passkey anlegen und braucht das Handy nicht mehr.
3. **QR-Code des Browsers:** Wenn der Browser beim Passkey „Anderes Gerät/Handy verwenden“ anbietet, geht das auch, braucht aber Bluetooth an beiden Geräten.
4. **Handy verloren oder neu:** Ein Admin erzeugt in Pocket ID einen neuen **Anmeldecode** (Abschnitt 6, Schritt 2). Den verlorenen Passkey beim Benutzer löschen.
5. **Kein geeignetes Handy:** Ein USB-Sicherheitsschlüssel (FIDO2, z. B. YubiKey, ca. 25–30 €) funktioniert als Passkey an jedem Rechner.

Auf **gemeinsam genutzten Kita-PCs** keinen persönlichen Passkey speichern. Dort Weg 2 nutzen oder im Kita-Netz die Anmeldung mit Passwort über `http://<Laptop-IP>:8080`.

Passkeys gehen ab iOS 16, Android 9, macOS 13 und Windows 10/11 (aktueller Browser), jeweils mit eingerichteter Displaysperre.

## 8. Passwort-Anmeldung

Von außen sperrt Caddy die Anmeldung mit Passwort immer. Im Kita-Netz (`http://<Laptop-IP>:8080`) gilt die Einstellung `NFC_OIDC_PASSWORD_LOGIN` in `.env`:

- `all` (Start): Alle dürfen im Kita-Netz zusätzlich mit Passwort anmelden. Gut für die Umstellung und für Gruppentablets.
- `admins`: Nur Leitung und Superadmin. **Empfohlen**, sobald alle Mitarbeitenden verknüpft sind. Gruppenaccounts sind davon nicht betroffen.
- `none`: Nur noch SSO. Fällt Pocket ID aus, kommt niemand mehr hinein.

Das Superadmin-Passwort als Notzugang behalten und sicher aufbewahren.

## 9. CrowdSec

CrowdSec wertet das Zugriffslog von Caddy aus und sperrt auffällige IPs für einige Stunden. Anfragen aus dem Kita-Netz (private Adressen) werden nie gesperrt.

Nützliche Befehle (im Ordner `/opt/zeiterfassung`):

```bash
docker compose exec crowdsec cscli metrics            # was wurde ausgewertet
docker compose exec crowdsec cscli alerts list        # erkannte Angriffe
docker compose exec crowdsec cscli decisions list     # aktuelle Sperren
docker compose exec crowdsec cscli decisions delete --ip 1.2.3.4   # Sperre aufheben
docker compose exec crowdsec cscli bouncers list      # Caddy muss hier auftauchen
```

**Datenschutz:** CrowdSec meldet erkannte Angriffe (IP-Adresse, Zeit, Art des Angriffs) an die zentrale CrowdSec-API und bekommt dafür die Liste bekannter Angreifer-IPs. Das sollte der Träger in sein Verarbeitungsverzeichnis aufnehmen. Wer das nicht möchte, setzt beim Dienst `crowdsec` in `docker-compose.yml` die Umgebungsvariable `DISABLE_ONLINE_API: "true"`. Dann sperrt CrowdSec nur noch nach eigenen Beobachtungen.

## 10. Von außen testen

Am Handy **WLAN ausschalten** und dann:

1. `https://zeit.example.de` öffnen: Schloss-Symbol, Anmeldeseite mit „Mit Kita-Konto anmelden“.
2. Über Pocket ID anmelden: Die App öffnet sich mit dem eigenen Konto.
3. Unter „Mit Passwort anmelden (Leitung)“ etwas eingeben: Meldung „nur im Kita-Netz möglich“.
4. `http://zeit.example.de` leitet auf `https://` um.

Optional: [SSL Labs](https://www.ssllabs.com/ssltest/) mit `zeit.example.de` aufrufen, Ergebnis sollte A oder besser sein.

## 11. Updates

- **Zeiterfassung, Pocket ID, CrowdSec:** Watchtower aktualisiert sie jede Nacht um 03:00 (Pocket ID innerhalb von Version 3).
- **Caddy** wird lokal gebaut, Watchtower kann es nicht aktualisieren. Einmal im Monat neu bauen:

  ```bash
  cd /opt/zeiterfassung && docker compose build --pull caddy && docker compose up -d caddy
  ```

  Oder automatisch per Cron (`sudo crontab -e`), jeden 1. des Monats um 03:30:

  ```
  30 3 1 * * cd /opt/zeiterfassung && docker compose build --pull caddy && docker compose up -d caddy
  ```

- **Sicherung:** Neben der Zeiterfassung auch das Volume `zeiterfassung_pocket-id-data` sichern (Benutzer und Passkeys), zusammen mit dem `POCKET_ID_ENCRYPTION_KEY`.

## 12. Fehlersuche

| Problem | Ursache und Lösung |
| --- | --- |
| Kein Zertifikat, im Caddy-Log `timeout during connect` oder `connection refused` | Port 80/443 nicht freigegeben, DNS zeigt woanders hin, oder DS-Lite ohne AAAA-Eintrag. `nslookup` prüfen und die Freigaben in der Fritzbox. Let's Encrypt erlaubt nur wenige Fehlversuche pro Stunde, also nach Änderungen etwas warten. |
| „Mit Kita-Konto anmelden“ führt zu einer Fehlermeldung | `docker compose logs nfc-time-tracking | grep -i oidc`. Client-ID/-Geheimnis prüfen und die Callback-URL in Pocket ID (muss genau `https://zeit.example.de/api/v1/auth/oidc/callback` lauten). |
| „Zu diesem SSO-Konto gibt es keinen Benutzer“ | Benutzername in Pocket ID und Zeiterfassung unterscheidet sich. |
| Von außen kommt plötzlich niemand mehr rein | `cscli decisions list`; ggf. Sperre löschen. `docker compose ps`: läuft `caddy`? |
| Ersteinrichtung „nur im Kita-Netz möglich“ | Abschnitt 5.1: am Laptop mit `/etc/hosts`-Eintrag öffnen. Über IPv6 haben auch Geräte im Kita-WLAN öffentliche Adressen und zählen deshalb als „außen“. |
| Passwort-Login im Kita-WLAN über `https://zeit…` gesperrt | Gleicher Grund (IPv6). Im Kita-Netz `http://<Laptop-IP>:8080` nutzen. |

## 13. Später: Nextcloud an Pocket ID anbinden

Pocket ID kann weitere Apps bedienen. Für Nextcloud:

1. In Pocket ID einen weiteren Client anlegen, Callback-URL `https://cloud.example.de/apps/user_oidc/code`.
2. In Nextcloud die App **„OpenID Connect user backend“** (`user_oidc`) installieren und unter **Verwaltung → OpenID Connect** Pocket ID eintragen (Discovery-URL `https://login.example.de/.well-known/openid-configuration`).
3. Läuft Nextcloud auf demselben Laptop, im `Caddyfile` einen weiteren Block mit `import schutz` und `reverse_proxy` zur Nextcloud anlegen.

## Technische Details

- Caddy läuft im **Host-Netz** des Laptops. Nur so sehen Caddy und CrowdSec bei IPv4 und IPv6 die echte Adresse der Besucher. Die übrigen Container hängen im Docker-Netz `intern` (172.30.80.0/24) mit festen Adressen; Caddy erscheint dort als `172.30.80.1`. Nur diese Adresse ist in App (`NFC_SERVER_TRUSTED_PROXIES`) und Pocket ID (`TRUST_PROXY`) als Proxy eingetragen; nur dann übernehmen sie die Besucher-IP aus `X-Forwarded-For` (wichtig für die Login-Bremse).
- „Kita-Netz“ heißt für Caddy: private Adressen (10.x, 172.16–31.x, 192.168.x, 127.x, fd00::/8).
- Die App erreicht Pocket ID über Caddy auf dem Laptop selbst (`extra_hosts`), nicht über die Fritzbox.
- Sicherheits-Header (CSP, HSTS usw.) setzt die App selbst; Caddy entfernt nur den `Server`-Header.
- HTTP/3 ist abgeschaltet, damit nur TCP 80/443 freigegeben werden müssen.
