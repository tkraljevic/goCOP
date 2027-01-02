package peers

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/db"
	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/repository"
)

// Uvoz prije je upisivao članstva prva, a ostalo redom nastanka; sad ide sve
// redom nastanka. Tablice poslije dovršenog uvoza moraju biti iste u oba reda,
// a poslije prekinutog uvoza i razmjene iste kao da prekida nije bilo. Tablice
// se pune kao u programu (primljeno u cmd/gocop).
//
// Računalo s ključem mreže uz primljeno i odlučuje o računima. Kad odbije
// zastarjelu izmjenu, upiše svoju verziju računa, noviju od svih u datoteci, pa
// ono što za taj račun stigne u kasnijoj seriji ne dođe na površinu (npr.
// telefon). To je greška koja ovisi samo o tome gdje padne granica serije i
// ista je u oba reda, a novi red granicu pomakne za broj članstava. Zato se
// ondje oba reda uspoređuju uz istu granicu. Ti testovi ne kažu da je takav
// telefon ispravan, samo da ga red uvoza ne mijenja. Prava, lozinka i
// uključenost računa o granici ne smiju ovisiti (TestPravaRacunaNeOviseOGraniciSerije).

// uProgramu: primljeno na površinu ide kao u programu
func uProgramu(s *Service) {
	s.rec.UzPrimljeno(repository.ZabiljeziZaPregled(s))
	s.OnApplied(func(ctx context.Context, vv []ledger.Version) error {
		if err := repository.OdbijZastarjele(ctx, s.db, s.rec, s, vv); err != nil {
			return err
		}
		if err := repository.UskladiIstekleUprave(ctx, s.db, s.rec, s); err != nil {
			return err
		}
		return repository.ApplyVersions(ctx, s.db, s.rec, vv)
	})
}

// istoRacunalo je isto računalo (ime, ključ i baza) kao s, u svojoj mapi, da se
// na njemu isto isproba na drugi način
func istoRacunalo(t *testing.T, s *Service) *Service {
	t.Helper()
	mapa := t.TempDir()
	var izvorna string
	var zauzeto, a, b int
	err := s.db.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&izvorna)
	if err == nil { // sve u samu datoteku baze, da se može prepisati
		err = s.db.QueryRow(`PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&zauzeto, &a, &b)
	}
	if err != nil || zauzeto != 0 {
		t.Fatalf("baza se ne da prepisati: zauzeto %d, %v", zauzeto, err)
	}
	put := filepath.Join(mapa, filepath.Base(izvorna))
	for _, ime := range []string{filepath.Base(izvorna), KeyFileName, NetworkKeyFileName} {
		sadrzaj, err := os.ReadFile(filepath.Join(filepath.Dir(izvorna), ime))
		if ime == NetworkKeyFileName && os.IsNotExist(err) {
			continue // ključ mreže ima samo jedno računalo
		}
		if err == nil {
			err = os.WriteFile(filepath.Join(mapa, ime), sadrzaj, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	baza, err := db.OpenDB(put)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { baza.Close() })
	n, err := LoadNode(put, s.node.ID, s.node.Name, "test")
	if err != nil {
		t.Fatal(err)
	}
	rec := ledger.New(baza, s.node.ID)
	rec.PostaviPotpisnika(n.PotpisnikVerzija(Protocol))
	d, err := NewService(baza, rec, n, Ports{})
	if err != nil {
		t.Fatal(err)
	}
	d.PostaviPretplate(pretplateNa(d))
	d.SetWantsAll(true)
	uProgramu(d)
	if d.DrziKljucMreze() != s.DrziKljucMreze() {
		t.Fatal("prijepis računala nema isti ključ mreže")
	}
	return d
}

// neUsporedjuje su tablice koje opisuju samo razgovor i uvoz, ne zapise.
// Knjiga se uspoređuje zasebno.
var neUsporedjuje = []string{"record_versions", "peer_sync", "cop_primljena", "razmjena_odbijeno", "rupe_knjige"}

// usporedba uspoređuje tablice istog računala, koje isti posao od istog
// polazišta obavi na više načina
type usporedba struct {
	polaziste *Service
	pocetak   string // prije prvog uvoza, u sekundi
}

var vrijemeUBazi = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d:\d\d(\.\d+)? \+0000 UTC`)

func novaUsporedba(polaziste *Service) usporedba {
	return usporedba{polaziste, time.Now().UTC().Format("2006-01-02 15:04:05")}
}

// napisao su oznake verzija koje je računalo s od polazišta samo upisalo
func (u usporedba) napisao(t *testing.T, s *Service) (out []string) {
	t.Helper()
	const upit = `SELECT version_id FROM record_versions WHERE node_id = '`
	prije := stupac(t, u.polaziste.db, upit+s.node.ID+`'`)
	return slices.DeleteFunc(stupac(t, s.db, upit+s.node.ID+`'`), func(id string) bool { return slices.Contains(prije, id) })
}

// tablice su retci svih tablica čvora s i oznake zapisa u knjizi. Vremena i
// oznake verzija koje je računalo od polazišta samo upisalo ovise samo o satu,
// pa umjesto njih stoji ista riječ.
func (u usporedba) tablice(t *testing.T, s *Service) map[string][]string {
	t.Helper()
	var svoje []string
	for _, id := range u.napisao(t, s) {
		svoje = append(svoje, id, "svoja verzija")
	}
	bezSvojih := strings.NewReplacer(svoje...)
	out := tabliceCvora(t, s)
	for _, retci := range out {
		for i, r := range retci {
			retci[i] = vrijemeUBazi.ReplaceAllStringFunc(bezSvojih.Replace(r), func(v string) string {
				if v[:len(u.pocetak)] < u.pocetak {
					return v
				}
				return "vrijeme uvoza"
			})
		}
		slices.Sort(retci)
	}
	return out
}

// tabliceCvora su retci svih tablica čvora s i oznake zapisa u knjizi
func tabliceCvora(t *testing.T, s *Service) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	for _, ime := range stupac(t, s.db, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`) {
		if slices.Contains(neUsporedjuje, ime) {
			continue
		}
		polja := stupac(t, s.db, `SELECT 'quote("' || name || '")' FROM pragma_table_info('`+ime+`')`)
		out[ime] = stupac(t, s.db, `SELECT `+strings.Join(polja, ` || '|' || `)+` AS red FROM "`+ime+`" ORDER BY red`)
	}
	out["knjiga"] = stupac(t, s.db, `SELECT entity || '|' || entity_id || '|' || node_id || '|' || archived || '|' || COUNT(*) AS red
		FROM record_versions GROUP BY entity, entity_id, node_id, archived ORDER BY red`)
	return out
}

func stupac(t *testing.T, baza *sql.DB, upit string) (out []string) {
	t.Helper()
	rows, err := baza.Query(upit)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var x sql.NullString
		if err := rows.Scan(&x); err != nil {
			t.Fatal(err)
		}
		out = append(out, x.String)
	}
	return out
}

// isteTablice javi svaku tablicu u kojoj se dva čvora razlikuju
func isteTablice(t *testing.T, sto string, ima, treba map[string][]string) {
	t.Helper()
	for ime := range treba {
		if slices.Equal(ima[ime], treba[ime]) {
			continue
		}
		nije := func(a, b []string) (out []string) {
			for _, x := range a {
				if !slices.Contains(b, x) {
					out = append(out, x)
				}
			}
			return out[:min(3, len(out))]
		}
		t.Errorf("%s, tablica %s se razlikuje: ima %d redaka, treba %d; viška %q, nedostaje %q", sto, ime,
			len(ima[ime]), len(treba[ime]), nije(ima[ime], treba[ime]), nije(treba[ime], ima[ime]))
	}
}

// uveziUzGranicu upiše sve iz knjige čvora a u dvije serije. granica je broj zapisa u
// prvoj seriji, ne računajući članstva. Po starom redu sva su članstva u prvoj
// seriji, a po novom svako ondje gdje je nastalo.
func uveziUzGranicu(t *testing.T, b, a *Service, granica int, stariRed bool) {
	t.Helper()
	clanstva, ostalo := poRedu(t, a)
	granica = min(granica, len(ostalo))
	jeUPrvoj := func(v ledger.Version) bool {
		if stariRed && v.Entity == EntityMemberships {
			return true
		}
		return v.VersionID <= ostalo[granica-1].VersionID
	}
	var serije [2][]ledger.Version
	for _, v := range redomNastanka(slices.Concat(clanstva, ostalo)) {
		i := 1
		if jeUPrvoj(v) {
			i = 0
		}
		serije[i] = append(serije[i], v)
	}
	if stariRed {
		clanstva = nil // već su u prvoj seriji
	}
	for _, serija := range serije {
		if _, err := b.primijeniPodBravom(ctxRub, serija, nil, clanstva...); err != nil {
			t.Fatal(err)
		}
	}
}

// poRedu su članstva i ostali zapisi iz knjige čvora s, redom nastanka
func poRedu(t *testing.T, s *Service) (clanstva, ostalo []ledger.Version) {
	t.Helper()
	vv, err := s.rec.InChannels(ctxRub, []string{""})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range redomNastanka(vv) {
		if v.Entity == EntityMemberships {
			clanstva = append(clanstva, v)
		} else {
			ostalo = append(ostalo, v)
		}
	}
	return clanstva, ostalo
}

// granicaUvoza je broj zapisa bez članstava koji su u prvoj seriji uvoza od
// čvora s: po starom redu svima prethode sva članstva
func granicaUvoza(t *testing.T, s *Service, stariRed bool) int {
	t.Helper()
	clanstva, ostalo := poRedu(t, s)
	if stariRed {
		return punaSerija - len(clanstva)
	}
	prva := redomNastanka(slices.Concat(clanstva, ostalo))[:punaSerija]
	n := 0
	for _, v := range prva {
		if v.Entity != EntityMemberships {
			n++
		}
	}
	return n
}

// izmjene su izmjene računa i dužnosti na jednom računalu
type izmjene struct {
	t *testing.T
	r *repository.UserRepository
}

func (i izmjene) nuzno(err error) {
	i.t.Helper()
	if err != nil {
		i.t.Fatal(err)
	}
}

// novi upiše račun s dužnošću u sektoru
func (i izmjene) novi(ime string, admin bool) uuid.UUID {
	i.t.Helper()
	u := adminRacun(ime)
	u.IsGlobalAdmin = admin
	sektor := "B"
	i.nuzno(i.r.CreateUser(&u, &models.Duty{Title: "Rukovoditelj sektora", Role: models.RoleSectorLeader,
		ScopeType: models.ScopeSector, SectorID: &sektor, IsActive: true}))
	return u.ID
}

func (i izmjene) izmijeni(id uuid.UUID, f func(*models.User)) {
	i.t.Helper()
	u, err := i.r.GetUserByID(id)
	i.nuzno(err)
	f(u)
	i.nuzno(i.r.UpdateUser(u))
}

func (i izmjene) imaDuznost(id uuid.UUID) bool {
	i.t.Helper()
	d, err := i.r.GetDutiesForUser(id)
	i.nuzno(err)
	return len(d) > 0
}

func (i izmjene) bezDuznosti(id uuid.UUID) {
	i.t.Helper()
	d, err := i.r.GetDutiesForUser(id)
	i.nuzno(err)
	i.nuzno(i.r.RevokeDuty(d[0].ID))
}

// uvozPrekoGranice složi mrežu u kojoj izvor ima račune koji se mijenjaju,
// brišu i čekaju odluku, zapise računala koje je primljeno tek poslije njih i,
// kad ključ mreže drži izvor, opoziv tog računala. Ispred izmjena je toliko
// zapisa ispune; s punaSerija-30 granica prve serije pada među izmjene.
func uvozPrekoGranice(t *testing.T, kljucKodPrimatelja bool, ispred int) (izvor, primatelj *Service) {
	t.Helper()
	cv := mrezaSKljucem(t, nil, "ured-a", "laptop-b")
	k, drugi := cv[0], cv[1]
	izvor, primatelj = k, drugi
	if kljucKodPrimatelja {
		izvor, primatelj = drugi, k
	}
	x := rubniCvor(t, "novi-clan")
	for _, s := range []*Service{k, drugi, x} {
		uProgramu(s)
		if _, err := s.db.Exec(`INSERT INTO sectors (id, name, vgo_name, center_cop) VALUES ('B', 'B', 'V', 'C')`); err != nil {
			t.Fatal(err)
		}
	}
	prije := izmjene{t, racuniNa(k)}
	stariAdmin, stari := prije.novi("staradmin", true), prije.novi("stari", false)
	prije.nuzno(prije.r.AddDuty(&models.Duty{UserID: stari, Title: "Uprava", Role: models.RoleNationalLeader, ScopeType: models.ScopeAll, IsActive: true}))
	razgovaraj(t, drugi, k)
	// kad izvor nema ključ, za ovo ne zna, pa su mu izmjene tog računa zastarjele
	prije.izmijeni(stari, func(u *models.User) { u.IsActive, u.PasswordHash = false, "s-kljuca" })
	for prije.imaDuznost(stari) {
		prije.bezDuznosti(stari)
	}

	broj := 0
	ispuna := func(n int) {
		vv := make([]ledger.Version, n)
		for i := range vv {
			broj++
			vv[i] = potpisanaU(t, izvor.node.key, izvor.node.ID, "", fmt.Sprintf("ispuna-%d", broj))
		}
		uKnjiguIzvora(t, izvor, vv)
	}
	na := izmjene{t, racuniNa(izvor)}
	izmjene{t, racuniNa(x)}.novi("racunclana", false)
	a1, o1, o2 := na.novi("admin1", true), na.novi("obican1", false), na.novi("obican2", false)
	ispuna(ispred)
	for i := range 6 {
		na.izmijeni(o1, func(u *models.User) { u.Phone = fmt.Sprintf("031 %d", i) })
		na.izmijeni(a1, func(u *models.User) { u.PasswordHash = fmt.Sprintf("s%d", i) })
		na.izmijeni(stari, func(u *models.User) { u.Phone = fmt.Sprintf("099 %d", i) })
	}
	na.izmijeni(stariAdmin, func(u *models.User) { u.PasswordHash = "nova" })
	m := primiIzravno(t, k, x)
	if izvor != k {
		if err := izvor.saveMembership(ctxRub, m); err != nil {
			t.Fatal(err)
		}
	}
	odClana, err := x.rec.InChannels(ctxRub, []string{""})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := izvor.primijeniPodBravom(ctxRub, odClana, nil); err != nil {
		t.Fatal(err)
	}
	ispuna(20)
	na.bezDuznosti(o1)
	na.nuzno(na.r.DeleteUser(o2))
	na.izmijeni(o1, func(u *models.User) { u.FullName = "Iva Ivić" })
	na.izmijeni(a1, func(u *models.User) { u.IsActive = false })
	if izvor == k {
		if _, err := k.RevokeMembership(ctxRub, x.node.ID); err != nil {
			t.Fatal(err)
		}
	}
	ispuna(1)
	return izvor, primatelj
}

func TestPovrsinaPoslijeUvozaIstaKaoPrije(t *testing.T) {
	for _, kljuc := range []bool{false, true} {
		izvor, polaziste := uvozPrekoGranice(t, kljuc, punaSerija-30)
		u := novaUsporedba(polaziste)
		zadnji := stupac(t, izvor.db, `SELECT entity_id FROM record_versions WHERE entity = '`+entitetProbe+`' ORDER BY version_id DESC LIMIT 1`)[0]
		uzRazmjenu := func(b *Service) map[string][]string {
			a := istoRacunalo(t, izvor)
			razgovaraj(t, b, a)
			razgovaraj(t, b, a)
			return u.tablice(t, b)
		}
		for _, put := range putoviUvoza {
			ime := fmt.Sprintf("%s, ključ mreže kod primatelja %v", put.ime, kljuc)
			var uvezeno, razmijenjeno map[string][]string
			t.Run(ime, func(t *testing.T) {
				prije, sada := istoRacunalo(t, polaziste), istoRacunalo(t, polaziste)
				// bez ključa i uz granicu koju je stari red stvarno imao
				uveziUzGranicu(t, prije, izvor, granicaUvoza(t, izvor, !kljuc), true)
				if _, err := put.uvezi(sada, izvor, "", t.TempDir()); err != nil {
					t.Fatal(err)
				}
				if napisao := len(u.napisao(t, sada)) > 0; napisao != kljuc {
					t.Fatalf("računalo je pri uvozu samo nešto upisalo: %v, a treba %v", napisao, kljuc)
				}
				uvezeno = u.tablice(t, sada)
				isteTablice(t, "dovršen uvoz", uvezeno, u.tablice(t, prije))
				razmijenjeno = uzRazmjenu(sada)
			})
			for _, k := range kvaroviNakonPrveSerije {
				t.Run(ime+", "+k.ime, func(t *testing.T) {
					b := istoRacunalo(t, polaziste)
					prekiniUvoz(t, put, k, b, izvor, zadnji)
					if slices.Equal(u.tablice(t, b)["users"], uvezeno["users"]) {
						t.Fatal("prekid nije izostavio nijednu izmjenu računa, pa test ništa ne provjerava")
					}
					isteTablice(t, "prekid i razmjena", uzRazmjenu(b), razmijenjeno)
				})
			}
		}
	}
}

// pravaRacunaCvora su lozinka, uključenost i zastavica administratora svih
// računa i njihove dužnosti, na čvoru s
func pravaRacunaCvora(t *testing.T, s *Service) []string {
	t.Helper()
	return append(
		stupac(t, s.db, `SELECT username || ': lozinka ' || password_hash || ', uključen ' || is_active || ', administrator ' || is_global_admin
			FROM users ORDER BY username`),
		stupac(t, s.db, `SELECT u.username || ': dužnost ' || d.role || ', opseg ' || d.scope_type || ', vrijedi ' || d.is_active
			FROM duties d JOIN users u ON u.id = d.user_id ORDER BY u.username, d.id`)...)
}

// Lozinka, uključenost i dužnosti računa isti su poslije uvoza po starom i po
// novom redu, gdje god padne granica serije
func TestPravaRacunaNeOviseOGraniciSerije(t *testing.T) {
	for _, kljuc := range []bool{false, true} {
		t.Run(fmt.Sprintf("ključ mreže kod primatelja %v", kljuc), func(t *testing.T) {
			izvor, polaziste := uvozPrekoGranice(t, kljuc, 0)
			_, ostalo := poRedu(t, izvor)
			cijela := istoRacunalo(t, polaziste)
			uveziUzGranicu(t, cijela, izvor, len(ostalo), false)
			treba := pravaRacunaCvora(t, cijela)
			if len(treba) < 5 || !slices.ContainsFunc(treba, func(r string) bool {
				return strings.HasPrefix(r, "stari: lozinka s-kljuca, uključen 0")
			}) {
				t.Fatalf("polazni računi nisu kakvi trebaju: %q", treba)
			}
			korak := 8 // bez ključa računalo pri uvozu ne odlučuje ni o čemu
			if kljuc {
				korak = 2
			}
			for granica := 1; granica < len(ostalo); granica += korak {
				for _, stariRed := range []bool{true, false} {
					b := istoRacunalo(t, polaziste)
					uveziUzGranicu(t, b, izvor, granica, stariRed)
					if ima := pravaRacunaCvora(t, b); !slices.Equal(ima, treba) {
						t.Errorf("granica %d, stari red %v: %q, a treba %q", granica, stariRed, ima, treba)
					}
				}
			}
		})
	}
}
