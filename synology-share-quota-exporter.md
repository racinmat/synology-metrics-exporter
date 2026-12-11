# Synology Shared Folder Quota Exporter

## Revize: běh pouze na samotném NASu

Tato sekce upravuje původní návrh níže. Záměrem je exporter provozovaný
v kontejneru na stejném Synology NASu, ze kterého sbírá data; vzdálené DSM
není požadavek. Volba zdroje dat zatím není uzavřena: nejprve je nutné
ověřit možnosti na konkrétní instalaci DSM. Ze samotné lokálnosti neplyne,
že je potřeba méně oprávnění nebo že je možné bezpečně vynechat autentizaci.

### Kandidáti a jejich kompromisy

1. **Lokální `synowebapi`:** DSM obsahuje nástroj pro lokální volání Web API.
   [Neoficiální dokumentace](https://github.com/akari-sora/synology-nas-cli/blob/main/docs/DSM-API-NOTES.md)
   uvádí spuštění pod rootem bez session jako `SYSTEM_ADMIN`. To může odstranit
   heslo i HTTP klienta, ale jde o široké administrátorské oprávnění, nikoli
   read-only rozhraní. Není ověřeno, zda nástroj funguje z izolovaného
   kontejneru, jaké DSM knihovny či IPC potřebuje ani zda vydrží aktualizace
   DSM. Samotné připojení binárky do kontejneru nestačí předpokládat jako
   funkční nebo bezpečné. Nezpřístupňovat kontejneru generické administrátorské
   rozhraní, host root filesystem ani Docker socket jen kvůli jednoduchosti.
2. **Btrfs qgroup:** lokální `btrfs qgroup show` může vracet čísla přímo v
   bajtech, ale [qgroup tvoří hierarchii](https://btrfs.readthedocs.io/en/latest/btrfs-qgroup.html)
   a rozlišují sdílená a exkluzivní data. Není prokázáno, že konkrétní qgroup,
   limit nebo `rfer` odpovídají údajům ve správci DSM při snapshotech a na
   všech podporovaných volume. Přístup k filesystemu a případná oprávnění
   kontejneru je nutné otestovat; read-only bind mount sám o sobě nezaručuje
   izolaci dat ani bezpečná oprávnění k ioctl. Nevynucovat `privileged` nebo
   `CAP_SYS_ADMIN` bez samostatného posouzení rizik.
3. **DSM Web API na stejném NASu:** zůstává proveditelnou záložní variantou,
   pokud lokální přístup vyžaduje příliš široká oprávnění. Stále vyžaduje
   účet, session a HTTPS; spojení může zůstat na NASu, ale adresa DSM z
   kontejneru a případné host networking se musí ověřit. Kontejnerové
   `localhost` obvykle není hostitelský `localhost`. Neoslabovat TLS jen proto,
   že služba běží lokálně. Podrobnosti původního API návrhu níže platí pouze
   pro tuto variantu.

Další možností je hostitelský plánovaný úkol s `synowebapi`, který atomicky
zapisuje `.prom` soubor pro
[textfile collector node_exporteru](https://github.com/prometheus/node_exporter#textfile-collector).
Nevyžaduje další HTTP exporter ani heslo, ale přesouvá kód a plánování na
hostitele a přestává sbírat synchronně při scrape. Root úkol by musel mít
rootem vlastněný kód i konfiguraci, nikým jiným nezapisovatelné, minimální
pevně určené příkazy a omezený výstupní adresář. Selhání sběru musí atomicky
nahradit soubor pouze stavovou metrikou; samostatná metrika času posledního
úspěšného běhu a alert na její stáří nebo chybějící data jsou nutné i pro
situaci, kdy plánovač nebo hostitelský úkol přestane běžet úplně. Tato varianta
není čistě kontejnerové nasazení a vyžaduje výslovný souhlas přednostně před
původním synchronním modelem.

### Postup před implementací

1. Zjistit verzi DSM, model/architekturu, souborové systémy a skutečnou
   konfiguraci node_exporteru. Žádné přihlašovací údaje ani kompletní
   neanonymizované odpovědi nesdílet.
2. Na hostiteli pouze pro čtení ověřit dostupnost a výstup lokálního
   `synowebapi` pro `SYNO.Core.Share list` včetně `additional` jako JSON pole.
   Úspěch tohoto pokusu nedokazuje možnost bezpečného volání z kontejneru.
   Zvlášť ověřit požadovaná oprávnění a přesnou podobu odpovědi na daném DSM.
3. Pokud jsou kvóty Btrfs dostupné, bez změny konfigurace porovnat výstup
   lokálního `btrfs qgroup show` a příslušnou hierarchii s DSM GUI pro několik
   složek, s limitem i bez limitu a se snapshoty. Ověřit volby dostupné ve
   verzi nástroje dodávané DSM. Nezapínat kvóty, nespouštět rescan a neměnit
   nastavení filesystemu v rámci zjišťování.
4. Pro každého životaschopného kandidáta ověřit z kontejneru požadované
   mounty, efektivní oprávnění a závislosti; porovnat bezpečnost a náročnost
   nasazení s Web API. Pokud lokální varianta není bezpečně proveditelná,
   nepovažovat absenci hesla za dostatečný důvod pro privilegovaný kontejner.
5. Teprve podle výsledků zvolit jeden zdroj dat a implementaci. Neověřená
   pole nepřevádět na `_bytes`, neodvozovat stav bez limitu ani neoznačovat
   částečný sběr za úplný. Bez ohledu na zdroj zachovat testy chyb, úplnosti,
   souběhu a porovnání s GUI uvedené níže, v míře relevantní pro zvolený model.

Původní návrh níže je výchozí podklad pro Web API a jednotlivé části, které
závisí na zdroji dat, síti, účtu nebo synchronním sběru, nejsou do dokončení
tohoto ověření závazným rozhodnutím. Názvy metrik a omezení jejich významu
zůstávají návrhem veřejného kontraktu.

## Cíl

Vytvořit malý samostatný Prometheus exporter pouze pro Btrfs kvóty sdílených
složek Synology DSM. Stávající
[`metrics.compose.yaml`](portainer-stacks/metrics.compose.yaml) již přes
`node-exporter` exportuje kapacitu celých mountpointů `/volume1`, `/volume2`,
atd. a přes `cadvisor` resp. `nut-exporter` řeší kontejnery a UPS. Nový
exporter proto nebude duplikovat CPU, paměť, síť, SMART, stav RAIDu ani
kapacitu volume.

Projekt je vhodné dát do samostatného veřejného repozitáře, například
`synology-share-quota-exporter`. Z tohoto home-setup repozitáře pak bude jen
použitý container image a konfigurace nasazení.

Tento dokument je zadání, nikoli popis hotového exporteru. API, image, účet,
integrace a dashboard zatím vyžadují implementaci a ověření.

## Rozhodnutí technologie

Pro první verzi použít:

- Go: aktuální podporovanou stabilní verzi, konkrétní verzi připnout v `go.mod`
  a build image při založení projektu
- standardní `net/http`, `encoding/json`, `context` a `testing`
- `github.com/prometheus/client_golang` pro custom collector a `/metrics`
- Go modules (`go.mod` a `go.sum`) pro správu závislostí
- multi-stage Docker build s malým runtime image a CA certifikáty
- GitHub Container Registry
- multi-arch image nejméně pro `linux/amd64` a `linux/arm64`
- MIT licenci

Při vývoji a údržbě s pomocí AI je cílem jednoduchá zpětná vazba: statické typy,
kompilátor, `gofmt`, `go vet` a testy zachytí část chyb již před nasazením.
Go má také jednoduché nasazení jednoho binárního souboru. To není důkaz, že je
pro AI vždy nejlepší; Python i Rust jsou použitelné alternativy. Rust může
přinést silnější bezpečnostní záruky, ale pro takto malého klienta může mít
vyšší složitost vývoje. Velikost image, paměť a náročnost vývoje je třeba
změřit, nikoli garantovat před implementací.

Nepřidávat webový framework ani obecnou YAML konfiguraci. Pro `/metrics`
stačí `net/http` a `promhttp` z Prometheus klienta.

### Proč nepoužít přímo `py-synologydsm-api`

Tato knihovna je aktivní a dobře dokumentuje potřebný DSM endpoint
`SYNO.Core.Share`, ale je asynchronní a slouží mnohem širšímu účelu. Její
custom model navíc obsluhuje `share_quota_used`, nikoli přímo limit
`quota_value`.

V Go projektu místo Python knihovny napsat malý synchronní klient pro:

1. vyhledání API přes `SYNO.API.Info`,
2. přihlášení přes `SYNO.API.Auth`,
3. seznam sdílených složek přes `SYNO.Core.Share`.

Klient má používat standardní Go HTTP knihovnu; přímou externí závislostí je
Prometheus klient. Jeho tranzitivní závislosti spravují Go modules.

## Zdroj dat v DSM

Začít ověřením `SYNO.Core.Share` metodou `list`. Následující parametry
jsou kandidát pro POST, nikoli záruka kompatibility se všemi verzemi DSM:

```json
{
  "api": "SYNO.Core.Share",
  "version": 1,
  "method": "list",
  "additional": "[\"share_quota\"]",
  "shareType": "all"
}
```

Potřebná pole jedné složky jsou:

| Pole | Význam |
|---|---|
| `name` | název sdílené složky |
| `vol_path` | volume, například `/volume1` |
| `quota_value` | kandidát na limit kvóty; jednotka a význam hodnot vyžadují ověření |
| `share_quota_used` | kandidát na využití; existující klient jej převádí z MiB |

Existující [py-synologydsm-api](https://github.com/mib1185/py-synologydsm-api)
poskytuje indicii pro převod využití; **neprokazuje tím jednotku limitu ani
chování všech verzí DSM**. Převod `hodnota × 1024 × 1024` použít pro dané
pole pouze tehdy, když jej potvrdí ověření oproti GUI. Podobně je
`quota_value == 0` jako neomezená kvóta zatím jen hypotéza. Ověřit i jiné
možné reprezentace neomezené kvóty.

Před implementací veřejného kontraktu porovnat API a GUI pro více nastavených
limitů a využití včetně prázdné a neomezené složky. Zaznamenat verzi DSM,
souborový systém, jednotky GUI, desetinné hodnoty a případné zaokrouhlení.
Dokud není převod každého pole ověřený, nesmí se daná hodnota publikovat jako
`_bytes`. Zkontrolovat také, zda účet vidí všechny požadované složky, zda
odpověď vyžaduje stránkování a zda se vrácený počet shoduje s `total`, je-li
přítomen. I při správném počtu nemusí účet vidět všechny složky.

Chybějící pole nikdy nenahrazovat nulou. Jsou-li obě pole u složky prokazatelně
nepodporována, nevydat její kvótové metriky; nejasný nebo částečný pár polí
hlásit jako chybu sběru, nikoli úspěšný úplný výsledek. Nepředpokládat, že
absence polí vždy znamená nepodporované volume. Prázdný seznam je platný pouze
pro správnou úplnou odpověď; ověřit jej proti GUI, protože chybné `additional`
může vrátit i prázdný úspěch.

Neoficiální [popis SYNO.Core.Share](https://github.com/iamjairo/SYNO-synology-dsm-api/blob/master/docs/api-reference/dsm-core/shares.md)
uvádí GET a požadavek na JSON pole v `additional`; chování POST, `SynoToken`
i stránkování ověřit na použité verzi DSM, nevyvozovat je z příkladu.

## Veřejné metriky

Exportovat pouze kvóty a minimální stav sběru:

```text
synology_share_quota_limit_bytes{share="Dokumenty",volume="/volume1"} 1099511627776
synology_share_quota_used_bytes{share="Dokumenty",volume="/volume1"} 879609302221
synology_share_quota_collection_success 1
synology_share_quota_collection_duration_seconds 0.12
```

| Metrika | Typ | Smysl |
|---|---|---|
| `synology_share_quota_limit_bytes` | gauge | nastavený limit; význam nuly určit až po ověření |
| `synology_share_quota_used_bytes` | gauge | aktuální využití podle DSM |
| `synology_share_quota_collection_success` | gauge | `1` = celý známý sběr je platný a úplný, jinak `0`; viditelnost účtu ověřit zvlášť |
| `synology_share_quota_collection_duration_seconds` | gauge | délka posledního sběru |

Labely mají zůstat pouze `share` a `volume`. Nepřidávat popis složky, UUID,
uživatele ani absolutní cestu. Tyto údaje by zvyšovaly kardinalitu bez
provozní hodnoty. Metriky budou typicky jen dvě série na jednu složku.

Podíl využití se nemá samostatně exportovat; v Grafaně se počítá z limitu a
využití:

```promql
synology_share_quota_used_bytes
/
(synology_share_quota_limit_bytes > 0)
```

Filtr `> 0` zabraňuje dělení nulou. Neomezené složky tento dotaz správně
vyloučí pouze tehdy, pokud se potvrdí jejich reprezentace nulou nebo se při
implementaci výslovně normalizuje na nulu. Pro zobrazení v procentech změnit
jednotku panelu na `percentunit` a použít maximální hodnotu `1`.

Metriky se musí sbírat synchronně při scrape. Exporter nemá vlastní timer,
scheduler ani cron. Vyhovuje tak modelu Prometheus a dovolí `vmagent`u řídit
interval jednou za 60 sekund.

## Chování při chybě

Při dočasné chybě DSM:

1. nevracet stará kvótová data jako platná,
2. nastavit `synology_share_quota_collection_success` na `0`,
3. zapsat do lokálního logu sanitizovanou chybu,
4. exportovat pouze self-metriky aktuálního sběru,
5. nevracet chybnou DSM/HTTP odpověď ve tvaru úspěšného sběru.

`up` od `vmagent`u pouze znamená, že `/metrics` odpovídá. Nezaručuje úspěšnou
komunikaci s DSM, proto se kontroluje zvlášť
`synology_share_quota_collection_success`.

Neplatný session ID (`SID`) se může jednou obnovit automatickým přihlášením.
Chyba oprávnění nebo nesprávné heslo se nesmí nekonečně opakovat uvnitř jednoho
scrape. `vmagent` provede další pokus podle svého intervalu 60 sekund.

Jeden časový limit musí pokrýt celý sběr včetně vyhledání API, přihlášení,
stránek a případného opakovaného přihlášení, nikoli každý HTTP request zvlášť.
Při více současných scrapech musí být práce ohraničená, data jednotlivých
scrapů oddělená a přístup k session bezpečný. Výchozí limit sběru 10 s musí
být kratší než scrape timeout 15 s, s rezervou pro serializaci odpovědi.
`promhttp` timeout sám o sobě nemusí zrušit běžící collector: DSM requesty
musí respektovat vlastní `context` s celkovým deadline.

Nelogovat:

- heslo,
- SID,
- SynoToken,
- celé URL s `_sid`,
- kompletní odpovědi DSM.

Pro diagnostiku stačí HTTP status, DSM error code, operace API a počet vrácených
složek.

## Konfigurace exporteru

Ponechat konfiguraci pouze v environment proměnných:

| Proměnná | Příklad | Povinná |
|---|---|---|
| `DSM_URL` | `https://greatlibrary.lan:5001` | ano |
| `DSM_USERNAME` | `quota_exporter` | ano |
| `DSM_PASSWORD_FILE` | `/run/secrets/dsm-password` | doporučeno |
| `DSM_PASSWORD` | hodnota jen pro lokální vývoj | alternativa |
| `DSM_TLS_VERIFY` | `true` | ne, výchozí `true` |
| `DSM_CA_FILE` | `/run/secrets/dsm-ca.pem` | ne |
| `LISTEN_ADDR` | `0.0.0.0` | ne |
| `LISTEN_PORT` | `9109` | ne |
| `DSM_TIMEOUT_SECONDS` | `10` | ne; celkový limit sběru, ne každého requestu |
| `LOG_LEVEL` | `INFO` | ne |

Pokud jsou nastavené `DSM_PASSWORD_FILE` i `DSM_PASSWORD`, exporter má při
startu skončit s jasnou chybou místo tichého výběru jedné hodnoty.

TLS má být ve výchozím stavu ověřované. Pokud DSM používá self-signed
certifikát, je správnější namountovat jeho CA přes `DSM_CA_FILE`. Vypnutí
ověření přes `DSM_TLS_VERIFY=false` použít jen jako dočasnou diagnostiku a
při startu vypsat varování. I při použití vlastní CA musí hostname v `DSM_URL`
odpovídat certifikátu; změna na IP sama o sobě TLS problém neřeší.

## DSM účet

Exporter musí vidět všechny sdílené složky, které mají být v Grafaně. Nejdřív
ověřit samostatný běžný DSM účet s přístupem ke všem potřebným sdíleným složkám.
Pokud DSM vrací přes `SYNO.Core.Share` jen omezený seznam nebo odmítne request,
je potřeba otestovat účet s administrátorským oprávněním.

Poznámka: DSM nemá pro každé API detailní read-only RBAC rolí. Když je pro
kompletní seznam kvót nutný administrátorský účet, musí to být:

- účet pouze pro tento exporter,
- s jedinečným dlouhým heslem,
- bez přístupu do jiných aplikací,
- bez opakovaného použití hesla jiných účtů,
- uložený v souboru mimo git,
- dostupný pouze NASu a Portaineru.

Přihlášení i následné API requesty mají používat HTTPS, aby se heslo a SID
nepřenášely v otevřeném textu.

## Struktura budoucího repozitáře

```text
.
├── .github/
│   ├── dependabot.yml
│   └── workflows/
│       ├── ci.yml
│       └── release.yml
├── cmd/
│   └── synology-share-quota-exporter/
│       └── main.go
├── internal/
│   ├── config/
│   │   ├── config.go
│   │   └── config_test.go
│   ├── dsm/
│   │   ├── client.go
│   │   ├── client_test.go
│   │   └── testdata/
│   │       ├── api_info.json
│   │       └── core_share.json
│   └── exporter/
│       ├── collector.go
│       └── collector_test.go
├── CHANGELOG.md
├── CONTRIBUTING.md
├── Dockerfile
├── LICENSE
├── go.mod
├── go.sum
├── README.md
├── SECURITY.md
└── ...
```

Struktura je orientační; nevytvářet balíčky navíc bez potřeby. `internal/dsm`
zná DSM API, přihlášení a ověřené jednotky odpovědi. Collector pracuje s
datovým modelem `ShareQuota`, nikoli s detaily DSM JSONu.

Pro vývoj použít `gofmt`, `go vet`, `go test` a GitHub Actions; Dependabot
pro Go modules, Docker a Actions závislosti. CI nesmí potřebovat živé DSM:
testy používají anonymizované fixture odpovědi a `httptest` server. Neexistující
či změněné API se testy s fixture samo neodhalí, proto je před release potřebné
i ověření na reálném DSM.

## Povinné testy

Testovat alespoň:

1. převod hodnot na bajty podle ověřených jednotek včetně desetinných hodnot a zaokrouhlení,
2. ověřenou reprezentaci neomezené kvóty,
3. chybějící kvótová pole,
4. částečnou odpověď s jedním chybějícím polem,
5. prázdný seznam složek,
6. opakované přihlášení po vypršení SID,
7. nesprávné heslo bez úniku hesla do logu nebo výjimky,
8. timeout a nedosažitelné DSM,
9. správné labely a Prometheus formát,
10. `collection_success == 0` a žádná stará kvótová data po chybě,
11. Unicode názvy sdílených složek,
12. více než jednu volume ve stejné odpovědi,
13. stránkování a neúplnou odpověď včetně nesouladu s `total`,
14. celkový deadline přes více requestů a souběžné scrape bez datových závodů,
15. TLS ověření, vlastní CA a zamítnutí nesprávného hostname,
16. neplatné hodnoty konfigurace a konflikt obou zdrojů hesla.

Před každým tagem ve zdrojovém projektu:

```sh
gofmt -l .
go vet ./...
go test -race ./...
docker build -t synology-share-quota-exporter:local .
```

Výstup `gofmt -l .` musí být prázdný. Race test potřebuje podporovaný
toolchain a C compiler; zajistit je v CI. Dále otestovat `/metrics`, připojení
ke skutečnému DSM a multi-arch build; samotný build nestačí jako ověření běhu.

## Docker image

Container má běžet:

- jako ne-root uživatel,
- read-only filesystemem,
- bez přidaných capabilities,
- s `no-new-privileges`,
- bez publikovaného host portu.

Nepoužívat `privileged`, PID namespace hosta, Docker socket ani mount celé
volumy. Exporter čte pouze API DSM. Multi-stage build má obsahovat CA bundle
pro ověřování HTTPS; u `scratch` je potřeba jej výslovně zkopírovat a otestovat
DNS, TLS i non-root běh. Použití `scratch` samo o sobě negarantuje nízkou
spotřebu paměti. Image a velikost porovnat po skutečném sestavení.

```yaml
services:
  synology-share-quota-exporter:
    image: ghcr.io/racinmat/synology-share-quota-exporter:0.1.0
    container_name: synology-share-quota-exporter
    restart: always
    networks:
      - vmagent-net
    environment:
      DSM_URL: https://greatlibrary.lan:5001
      DSM_USERNAME: quota_exporter
      DSM_PASSWORD_FILE: /run/secrets/dsm-password
    volumes:
      - /volume1/docker/secrets/dsm-quota-exporter-password:/run/secrets/dsm-password:ro
    read_only: true
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
    labels:
      - "com.centurylinklabs.watchtower.enable=true"
```

Hodnota `image` je jen cílový tvar; prvních několik verzí nasadit podle
konkrétního release tagu, ne podle `latest`.

Ukázka předpokládá, že certifikát DSM je důvěryhodný v image a obsahuje
`greatlibrary.lan`. Jinak navíc připojit CA soubor read-only a nastavit
`DSM_CA_FILE`. Název sítě v ukázce je Compose klíč existujícího stacku.

Soubor s heslem musí být čitelný pro UID ne-root procesu v kontejneru. Ovšem
nemá být čitelný běžným uživatelům DSM; konkrétní UID a mode nastavit až podle
finálního Docker image.

## Integrace do stávajícího monitoringu

Exporter přidat jako další službu do existujícího stacku
[`metrics.compose.yaml`](portainer-stacks/metrics.compose.yaml), ale až po
ověření standalone obrazu.

Služba musí být ve stejné síti `vmagent-net` jako `vmagent`. Host port není
potřeba. Do
[`configs/prometheus.yml`](portainer-stacks/configs/prometheus.yml) přidat
samostatný job:

```yaml
  - job_name: synology-share-quota
    scrape_interval: 60s
    scrape_timeout: 15s
    static_configs:
      - targets: ['synology-share-quota-exporter:9109']
```

`vmagent` pak přidá již používané externí labely `cluster=...` a `vm=...`;
exporter je nemá sám nastavovat.

Po změně souboru v repozitáři zajistit jeho aktualizaci také na skutečném
NAS mountu `/volume1/docker/vmagent-configs/prometheus.yml`; ověřit načtení
změněné konfigurace ve vmagentu. Compose může fyzickou síť pojmenovat s
prefixem projektu; `vmagent-net` není nutně jméno pro `docker run --network`.

## Grafana

Minimální dashboard:

1. tabulka aktuálního využití a limitu každé složky,
2. bar gauge pro procentní využití jen složek s limitem,
3. time series využití a limitu,
4. panel `collection_success`,
5. čas poslední změny využití není nutné exportovat zvlášť.

Základní upozornění:

```promql
synology_share_quota_used_bytes
/
(synology_share_quota_limit_bytes > 0)
>= 0.8
```

Další prahy použít v Grafaně: warning 80 %, critical 95 %. Alarmovat také na:

```promql
synology_share_quota_collection_success == 0
```

a na:

```promql
up{job="synology-share-quota"} == 0
```

`up == 0` samo neupozorní na úplně chybějící target; pro něj zvlášť zvážit
`absent_over_time(up{job="synology-share-quota"}[5m])` a nastavit odpovídající
chování Grafana alertu při `No data`.

## Postup vytvoření a nasazení

1. V DSM ověř, že kvóty jsou nastavené na Btrfs volume.
2. Vytvoř dedikovaný testovací účet a ověř jeho přístup ke
   `SYNO.Core.Share`.
3. Na testovací instanci nebo bezpečně v lokálním prostředí ověř
   `SYNO.API.Info`, `SYNO.API.Auth` a `SYNO.Core.Share`, případný SynoToken,
   stránkování, úplnost seznamu a oprávnění. Přihlašovací údaje ani SID
   neukládej do historie příkazů a výstupy před sdílením anonymizuj.
4. Pro více složek porovnej limit, využití a stav bez limitu v API a DSM GUI
   podle části „Zdroj dat v DSM“. Při nesouladu pozastav vydání metrik.
5. Vytvoř nový veřejný repozitář se strukturou výše.
6. Implementuj Go DSM klient a fixture testy.
7. Implementuj custom collector a otestuj výsledný Prometheus formát,
   timeout i souběh; spusť kontroly uvedené výše.
8. Sestav image jako ne-root a otestuj ho proti živému NASu včetně TLS.
9. Ověř lokální `/metrics`.
10. Přidej service do metrics stacku bez host portu.
11. Přidej scrape job, reloadni vmagent stack a sleduj target stav.
12. Ověř metriky v Grafana Explore.
13. Teprve potom přidej dashboard panely a alerty.
14. Vydání označ release tagem a pushni multi-arch image do GHCR.

## Debugging

### Exporter nemůže přistoupit k DSM

Minimální Go image nemusí obsahovat shell ani diagnostické nástroje. Připoj
dočasný diagnostický kontejner ke stejné skutečné Docker síti jako `vmagent`;
nejprve na NASu zjisti její jméno:

```sh
docker inspect vmagent --format '{{range $name, $network := .NetworkSettings.Networks}}{{println $name}}{{end}}'
```

Pokud je vypsáno více sítí, zvol síť metrics stacku. Do `NETWORK` dosaď skutečné
jméno a z diagnostického kontejneru ověř DNS, síť i HTTPS:

```sh
docker run --rm --network NETWORK curlimages/curl:8.17.0 \
  -v --connect-timeout 5 https://greatlibrary.lan:5001/
```

TLS chyba po navázání spojení se liší od chyby DNS nebo síťového timeoutu.
Při podezření na DNS můžeš otestovat směrování přes IP se zachováním hostname
pro TLS:

```sh
docker run --rm --network NETWORK curlimages/curl:8.17.0 \
  -v --connect-timeout 5 --resolve greatlibrary.lan:5001:192.168.0.2 \
  https://greatlibrary.lan:5001/
```

Pokud port není dostupný, zkontroluj DSM firewall a routování z Docker bridge.

### TLS chyba

Výše uvedený `curl` ověřuje certifikát i hostname pomocí CA bundle
diagnostického image, který se může lišit od bundle exporteru. Pokud DSM
certifikátu důvěřuje jen lokální CA, otestuj ji také explicitně:

```sh
docker run --rm --network NETWORK \
  -v /volume1/docker/secrets/dsm-ca.pem:/tmp/dsm-ca.pem:ro \
  curlimages/curl:8.17.0 \
  --cacert /tmp/dsm-ca.pem -v https://greatlibrary.lan:5001/
```

Pokud DSM certifikát důvěřuje jen lokální CA, namountuj její PEM soubor a
nastav `DSM_CA_FILE` i u exporteru. Ověř v jeho logu, že skutečně používá
správnou CA a hostname. Nepoužívat trvale `DSM_TLS_VERIFY=false`.

### Chyba přihlášení

1. Ověř uživatele a heslo přihlášením do DSM.
2. Otestuj, zda má účet povolené běžné DSM přihlášení.
3. Ověř, zda 2FA nevyžaduje jednorázový kód.
4. Sleduj log DSM a exporteru.
5. Pokud selže pouze `SYNO.Core.Share`, zkontroluj kromě oprávnění i API
   verzi, parametry a případný SynoToken; samotná chyba neprokazuje její příčinu.

### `collection_success` je 1, ale kvóty chybí

1. Ověř `additional=["share_quota"]` v requestu.
2. Ověř použitou HTTP metodu a parametry vůči zjištěnému chování dané verze DSM.
3. Ověř, že účet vidí stejné složky jako administrátor v DSM.
4. Ověř, zda příslušné volume používá Btrfs.
5. Vyber jednu položku API a zkontroluj, zda jsou současně přítomné
   `quota_value` i `share_quota_used`.
6. Porovnej počet položek s GUI a případným `total`; zkontroluj stránkování.

### Metriky jsou lokálně dostupné, ale nejsou v Grafaně

1. Ověř endpoint dočasným containerem ve stejné Docker síti; `NETWORK` nahraď
   skutečným jménem z `docker inspect vmagent` výše:

   ```sh
   docker run --rm --network NETWORK curlimages/curl:8.17.0 \
     -fsS http://synology-share-quota-exporter:9109/metrics
   ```

2. Otevři `http://greatlibrary.lan:8429/targets`.
3. Target `synology-share-quota` musí mít stav `UP`.
4. Podívej se do logů `vmagent`; hledej `scrape failed`.
5. V Grafana Explore dotazem:

   ```promql
   {job="synology-share-quota"}
   ```

   nejprve zkontroluj, zda vůbec přicházejí sample.
6. Pokud target je `UP`, ale data přichází s chybou, zkontroluj
   `collection_success`.

### Správný poměr vrací `0` nebo `No data`

- `0` může znamenat prázdnou složku.
- `No data` je očekávané pro nulový limit, protože jej filtr odstraní. Zda to
  odpovídá neomezené složce, závisí na ověřené reprezentaci kvóty.
- Hodnota nad `1` je varování: využití převyšuje nastavenou kvótu nebo nejsou
  v proměnné hodnoty ve stejné jednotce. Porovnej labely `share` a `volume`
  a ověř převody obou hodnot na bajty.

## Rozsah, který záměrně nepatří do první verze

- CPU, paměť, teplota nebo stav disků,
- kapacita celého volume,
- RAID a SMART metriky,
- uživatelské/group kvóty,
- velikost jednotlivých podsložek,
- automatické mapování `du`,
- zápis kvót do DSM,
- vlastní timer mimo Prometheus scrape,
- vlastní webové UI.

Tím se vyhneme duplikaci současného `node-exporter`u a projekt zůstane
dostatečně malý pro dlouhodobou údržbu.
