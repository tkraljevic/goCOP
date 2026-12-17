GOLANGCI_VERSION := v2.14.0
GREMLINS_VERSION := v0.6.0
QUALITY_ROOT := $(CURDIR)
QUALITY_OUT ?= $(QUALITY_ROOT)/.quality
QUALITY_BASELINE ?= $(QUALITY_ROOT)/quality/baseline.json
# sve: coverage pa race (lokalno); coverage: bez racea (posao testovi na GitHubu)
QUALITY_TESTOVI ?= sve
# race, race-ostali ili race-prognoza (poslovi race na GitHubu)
RACE_DIO ?= race

.PHONY: quality quality-tools quality-report quality-test quality-baseline quality-deep quality-puni-race quality-race provjera-registara stanje-registara

# Preskače prevođenje kad je ista verzija već prevedena (lokalno ili iz
# predmemorije na GitHubu); dev/quality ionako provjerava verziju.
quality-tools:
	@if "$(QUALITY_ROOT)/bin/quality/golangci-lint" version 2>/dev/null | grep -q "version $(GOLANGCI_VERSION:v%=%) "; then \
		echo "golangci-lint $(GOLANGCI_VERSION) je već preveden"; \
	else \
		GOBIN="$(QUALITY_ROOT)/bin/quality" go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION); \
	fi

quality-test:
	cd dev/quality && go test -race ./...

quality: quality-test
	cd dev/quality && go run . -root "$(QUALITY_ROOT)" -out "$(QUALITY_OUT)" -baseline "$(QUALITY_BASELINE)" -testovi "$(QUALITY_TESTOVI)"
	@$(MAKE) --no-print-directory stanje-registara

quality-report: quality-test
	cd dev/quality && go run . -root "$(QUALITY_ROOT)" -out "$(QUALITY_OUT)" -baseline "$(QUALITY_BASELINE)" -report-only

# Izričita odluka nakon pregleda diff-a izvještaja, nikad automatski u PR-u.
# Mjeri bez racea (-testovi coverage), kao posao testovi na GitHubu.
quality-baseline:
	@test "$(ACCEPT_BASELINE)" = "yes" || (echo 'Potrebno: make quality-baseline ACCEPT_BASELINE=yes'; exit 1)
	cd dev/quality && go run . -root "$(QUALITY_ROOT)" -out "$(QUALITY_OUT)" -baseline "$(QUALITY_BASELINE)" -record-baseline -testovi coverage

# Samo testovi pod raceom, s istim iznimkama kao quality; prognoza u
# dijelovima usporedo (poslovi race i race-prognoza u provjera.yml)
quality-race:
	cd dev/quality && go run . -root "$(QUALITY_ROOT)" -out "$(QUALITY_OUT)" -testovi "$(RACE_DIO)"

# Jednom tjedno na GitHubu (posao puni-race u provjera.yml): svi testovi pod
# race nadzorom i u tuđim paketima (SQLite, x/crypto), bez coveragea i bez
# usporedbe s baselineom. Traje dulje od testova u make quality.
quality-puni-race:
	cd dev/quality && go run . -root "$(QUALITY_ROOT)" -out "$(QUALITY_OUT)" -puni-race

# Isključivo zasebna čista kopija: Gremlins mijenja izvorne datoteke.
quality-deep:
	@test -n "$(MUTATION_ROOT)" || (echo 'Postavite MUTATION_ROOT na zasebnu čistu kopiju; vidi docs/CODE_QUALITY.md'; exit 1)
	GOBIN="$(QUALITY_ROOT)/bin/quality" go install github.com/go-gremlins/gremlins/cmd/gremlins@$(GREMLINS_VERSION)
	cd dev/quality && go run . -root "$(QUALITY_ROOT)" -mutation-root "$(MUTATION_ROOT)" -mutation-package "$(MUTATION_PACKAGE)" -out "$(QUALITY_OUT)"

# Provjere registara na stvarnim podacima (Batina i Vukovar na Dunavu, kota
# nule iz elaborata, cjelovitost registara), obavezno prije svakog izdanja.
# Trebaju cijeli izvoz registara u data/ u korijenu repozitorija: sections,
# watercourses, territories, section_territories, objekti_bp16 i
# organizacija (.json). Odakle je koja datoteka, piše u docs/INSTALACIJA.md,
# odjeljak „Podaci koji nisu u repozitoriju” (sections.json slaže alat
# prijepis-dionica, izvan repozitorija). Brojke u provjerama su brojke
# izvoza s kojim je napunjen prvi čvor; uz noviji izvoz razlike se
# pregledaju i brojke mijenjaju svjesno, s razlogom u commitu. Bez cijelog
# izvoza provjere padaju, ne preskaču se, i kažu koje datoteke nema; izvoz
# se tada prije izdanja vraća iz pričuve ili slaže iznova. Ostale provjere
# rade na izmišljenom skupu testdata/sektor-p i ne trebaju ništa. Kad je u
# data/ i baza čvora (gocop.db), testovi se usput pregledaju prema imenima
# iz nje: nijedan ne smije nositi stvarno ime, korisničko ime ni broj
# mobitela; korisničko ime i u složenici i velikim slovima, a ime iz pomoći
# smije biti samo u testu koji pomoć čita. Pregled ne nalazi samo prezime ni
# samo ime, pa ne zamjenjuje čitanje testa. Uz istu bazu provjerava se i da
# su sve letve parova obala i rekonstrukcije rupe u registru, jer par se drži
# šifre letve. Baza se otvara samo za čitanje.
provjera-registara:
	GOCOP_REGISTRI=obavezno $(if $(wildcard data/gocop.db),GOCOP_STVARNA_BAZA="$(CURDIR)/data/gocop.db") go test -count=1 ./internal/db/
	$(if $(wildcard data/gocop.db),GOCOP_STVARNA_BAZA="$(CURDIR)/data/gocop.db") go test -count=1 -run '^TestParoviObalaURegistru$$' ./internal/prognoza/

# Bez izvoza registara u data/ provjere registara se preskaču, a go test bez
# -v preskakanje ne ispisuje, ni u make quality ni na GitHubu. Ovaj cilj kaže
# jesu li izvedene i, ako nisu, što im treba; na GitHubu i kao upozorenje u
# sažetku provjere. make quality ga pokreće na kraju.
stanje-registara:
	go test -count=1 -v -run '^TestStanjeProvjeraRegistara$$' ./internal/db/
