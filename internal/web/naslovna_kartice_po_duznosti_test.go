package web

import (
	"context"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Kartice Naslovne po dužnosti: osoba s više dužnosti iste vrste vidi
// karticu te vrste za svaku. Osobe, sektori i područja su izmišljeni.

var zapisiNaslovnu = flag.Bool("zapisi-naslovnu", false, "zapiši Naslovnu osoba s jednom dužnošću u testdata")

// duznostNaslovne je valjana dužnost uloge na sektoru i području (0: bez
// područja)
func duznostNaslovne(uloga models.Role, sektor string, area int) models.Duty {
	d := models.Duty{Role: uloga, IsActive: true, SectorID: &sektor}
	if area != 0 {
		d.AreaID = &area
	}
	return d
}

// osobaNaslovne je osoba s danim dužnostima, redom kojim su upisane
func osobaNaslovne(duznosti ...models.Duty) *models.UserPermissions {
	u := models.User{ID: uuid.MustParse("00000000-0000-0000-0000-000000000016"), FullName: "Pero Proba", Duties: duznosti}
	return &models.UserPermissions{User: u, AllowedSectors: map[string]bool{"B": true}}
}

// osobeJedneDuznosti su osobe s po jednom dužnošću svake vrste koju ova
// izmjena dira
var osobeJedneDuznosti = []struct {
	ime   string
	perms func() *models.UserPermissions
}{
	{"podrucje", func() *models.UserPermissions { return osobaNaslovne(duznostNaslovne(models.RoleAreaLeader, "B", 16)) }},
	{"ugovor", func() *models.UserPermissions {
		return osobaNaslovne(duznostNaslovne(models.RoleContractOfficerA2, "B", 16))
	}},
	{"usluga", func() *models.UserPermissions {
		return osobaNaslovne(duznostNaslovne(models.RoleServiceLeaderForeman, "B", 16))
	}},
	{"skladiste", func() *models.UserPermissions {
		return osobaNaslovne(duznostNaslovne(models.RoleWarehouseKeeper, "B", 16))
	}},
	{"skladiste-sektora", func() *models.UserPermissions {
		return osobaNaslovne(duznostNaslovne(models.RoleWarehouseKeeper, "B", 0))
	}},
}

// okolinaKarticaDuznosti je Naslovna s izvorima koji ne ovise o satu
func okolinaKarticaDuznosti(t *testing.T) *okolinaNaslovne {
	t.Helper()
	o := novaOkolinaNaslovne(t)
	o.h.SetIzvori(IzvoriNaslovne{
		Podrucja: func(string) ([]models.Area, error) {
			return []models.Area{{ID: 16, Name: "Mali sliv Proba"}, {ID: 17, Name: "Mali sliv Druga"}}, nil
		},
		StanjaSektora: func(context.Context, string) (map[string]models.StanjeObrane, []models.Section, error) {
			return nil, []models.Section{{Code: "B.16.1", AreaID: 16}, {Code: "B.17.1", AreaID: 17}}, nil
		},
	})
	return o
}

// ispisNaslovne su kartice Naslovne osobe i tijelo svake od njih, redom.
// Zaglavlje i izbornik stranice nisu u ispisu, jer s dužnostima nemaju veze.
func ispisNaslovne(o *okolinaNaslovne, perms *models.UserPermissions) string {
	var b strings.Builder
	stranica := o.zovi("/", perms).Body.String()
	const pocetak, kraj = `<section class="kartica-naslovne"`, "</section>"
	if i, j := strings.Index(stranica, pocetak), strings.LastIndex(stranica, kraj); i >= 0 && j > i {
		b.WriteString(stranica[i : j+len(kraj)])
	}
	for _, id := range karticeUloge(perms) {
		b.WriteString("\n=== " + id + " ===\n")
		b.WriteString(o.zovi("/naslovna/kartica/"+id, perms).Body.String())
	}
	return inacicaIkona.ReplaceAllString(b.String(), "")
}

// inacicaIkona je dodatak adresi ikone po kojem preglednik zna da je nova;
// ima ga ili nema prema tome je li ga koji raniji test postavio
var inacicaIkona = regexp.MustCompile(`\?v=[0-9a-f]+`)

// Osobi s jednom dužnošću kartice Naslovne iste su do zadnjeg znaka kao prije
// izmjene (testdata/naslovna_jedna_duznost_<osoba>.html, zapisano prije
// izmjene s -zapisi-naslovnu).
func TestNaslovnaJedneDuznostiIsta(t *testing.T) {
	for _, osoba := range osobeJedneDuznosti {
		t.Run(osoba.ime, func(t *testing.T) {
			ispis := ispisNaslovne(okolinaKarticaDuznosti(t), osoba.perms())
			put := filepath.Join("testdata", "naslovna_jedna_duznost_"+osoba.ime+".html")
			if *zapisiNaslovnu {
				if err := os.WriteFile(put, []byte(ispis), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			prije, err := os.ReadFile(put)
			if err != nil {
				t.Fatal(err)
			}
			if ispis != string(prije) {
				t.Errorf("Naslovna osobe s jednom dužnošću (%s) promijenila se:\n%s", osoba.ime, prvaRazlika(string(prije), ispis))
			}
		})
	}
}

// prvaRazlika je okolina prvog znaka po kojem se dva ispisa razlikuju
func prvaRazlika(a, b string) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	od := max(i-200, 0)
	return "prije: …" + a[od:min(i+200, len(a))] + "\nsada:  …" + b[od:min(i+200, len(b))]
}

// istekla i neaktivna mijenjaju dužnost tako da ne vrijedi
func istekla(d models.Duty) models.Duty {
	jucer := time.Now().AddDate(0, 0, -1)
	d.ExpiresAt = &jucer
	return d
}

func neaktivna(d models.Duty) models.Duty {
	d.IsActive = false
	return d
}

// Osoba s više dužnosti iste vrste vidi karticu te vrste za svaku, redom
// kojim su upisane, s područjem ili ugovorom u naslovu; isto područje iz
// dviju dužnosti jednom; istekla i neaktivna dužnost kartice nemaju, a
// kartica koje osoba nema ne otvara se.
func TestNaslovnaKarticePoDuznosti(t *testing.T) {
	for _, s := range []struct {
		ime     string
		perms   *models.UserPermissions
		kartice []string          // očekivane oznake na popisu (samo vrste koje se slažu po dužnosti)
		naslovi map[string]string // kartica → naslov tijela
		nema    []string          // oznake koje se ne smiju otvoriti
	}{
		{"područje",
			osobaNaslovne(duznostNaslovne(models.RoleAreaLeader, "B", 16), duznostNaslovne(models.RoleAreaDeputy, "B", 17),
				duznostNaslovne(models.RoleAreaDeputy, "B", 16), istekla(duznostNaslovne(models.RoleAreaLeader, "B", 18)),
				neaktivna(duznostNaslovne(models.RoleAreaLeader, "B", 19))),
			[]string{"podrucje", "podrucje@2", "zadaci-podrucja", "zadaci-podrucja@2", "crpne-stanice", "crpne-stanice@2", "ustave", "ustave@2"},
			map[string]string{"zadaci-podrucja": "Zadaci vodočuvarima · BP 16", "zadaci-podrucja@2": "Zadaci vodočuvarima · BP 17",
				"crpne-stanice@2": "Crpne stanice · BP 17", "ustave": "Ustave · BP 16"},
			[]string{"podrucje@3", "zadaci-podrucja@3", "ustave@0", "ustave@x"}},
		{"ugovor",
			osobaNaslovne(duznostNaslovne(models.RoleContractOfficerA2, "B", 16), duznostNaslovne(models.RoleContractOfficerA2, "B", 17),
				istekla(duznostNaslovne(models.RoleContractOfficerA2, "B", 18))),
			[]string{"ugovor", "ugovor@2", "nalozi", "nalozi@2"},
			map[string]string{"ugovor": "Ugovor · A.02 · BP 16", "nalozi@2": "Nalozi · A.02 · BP 17"},
			[]string{"ugovor@3", "nalozi@3"}},
		{"izvođač",
			osobaNaslovne(duznostNaslovne(models.RoleServiceLeaderForeman, "B", 17), duznostNaslovne(models.RoleServiceLeaderForeman, "B", 16),
				duznostNaslovne(models.RoleServiceLeaderForeman, "B", 17)),
			[]string{"dnevnik-radova", "dnevnik-radova@2", "nalozi-ovlastenika", "nalozi-ovlastenika@2", "ljudi-na-terenu", "ljudi-na-terenu@2"},
			map[string]string{"dnevnik-radova": "Dnevnik radova · BP 17", "ljudi-na-terenu@2": "Na terenu danas · BP 16"},
			[]string{"dnevnik-radova@3"}},
		{"skladištar",
			osobaNaslovne(duznostNaslovne(models.RoleWarehouseKeeper, "B", 16), duznostNaslovne(models.RoleWarehouseKeeper, "C", 0),
				duznostNaslovne(models.RoleWarehouseKeeper, "B", 16)),
			[]string{"skladiste", "skladiste@2", "sredstva-na-terenu", "sredstva-na-terenu@2", "promet-sredstava", "promet-sredstava@2"},
			map[string]string{"skladiste": "Skladište · BP 16", "sredstva-na-terenu@2": "Na terenu · Sektor C"},
			[]string{"skladiste@3"}},
	} {
		t.Run(s.ime, func(t *testing.T) {
			o := novaOkolinaNaslovne(t)
			var popis []string
			for _, id := range karticeUloge(s.perms) {
				if _, ima := brojDuznostiKartice[osnovaKartice(id)]; ima {
					popis = append(popis, id)
				}
			}
			if strings.Join(popis, ",") != strings.Join(s.kartice, ",") {
				t.Errorf("kartice: %v, želim %v", popis, s.kartice)
			}
			stranica := o.zovi("/", s.perms).Body.String()
			for _, id := range s.kartice {
				if !strings.Contains(stranica, `id="kartica-`+id+`"`) || !strings.Contains(stranica, `data-lijeno="/naslovna/kartica/`+id+`"`) {
					t.Errorf("Naslovna nema karticu %s", id)
				}
			}
			for id, naslov := range s.naslovi {
				w := o.zovi("/naslovna/kartica/"+id, s.perms)
				if w.Code != 200 || !strings.Contains(w.Body.String(), `id="kartica-`+id+`"`) || !strings.Contains(w.Body.String(), ">"+naslov+"<") {
					t.Errorf("%s: %d, želim naslov %q:\n%s", id, w.Code, naslov, w.Body.String())
				}
			}
			for _, id := range s.nema {
				if w := o.zovi("/naslovna/kartica/"+id, s.perms); w.Code != 404 {
					t.Errorf("%s: %d, želim 404", id, w.Code)
				}
			}
		})
	}
}

// Glava kartice područja druge dužnosti piše njezino područje, a dužnost
// koja je u međuvremenu istekla daje karticu „istekla”, ne tuđe područje.
func TestKarticaPodrucjaDrugeDuznosti(t *testing.T) {
	p := osobaNaslovne(duznostNaslovne(models.RoleAreaLeader, "B", 16), duznostNaslovne(models.RoleAreaLeader, "B", 17))
	if k := lijenaKarticaPodrucja(p, "podrucje@2"); k.Naslov != "BP 17" || k.ID != "podrucje@2" || k.Lijeno != "/naslovna/kartica/podrucje@2" {
		t.Errorf("glava druge: %+v", k)
	}
	if k := lijenaKarticaPodrucja(p, "podrucje@3"); k.Naslov != "Branjeno područje" {
		t.Errorf("glava nepostojeće: %+v", k)
	}
	o := novaOkolinaNaslovne(t)
	r := httptest.NewRequest(http.MethodGet, "/naslovna/kartica/podrucje@3", nil)
	if k := o.h.karticaRukovoditeljaBP(r, p, "podrucje@3", time.Now()); k.Prazno == nil || !strings.Contains(k.Prazno.Tekst, "istekla") {
		t.Errorf("istekla dužnost: %+v", k)
	}
	if k := o.h.karticaUsluga(r, p, "ugovor@2", time.Now()); k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno {
		t.Errorf("ugovor bez dužnosti: %+v", k)
	}
	if k := o.h.karticaSkladistara(r, p, "skladiste@2", time.Now()); k.Prazno == nil || k.Prazno.Vrsta != PraznoNedostupno {
		t.Errorf("skladište bez dužnosti: %+v", k)
	}
	if rbDuznosti("podrucje@x") != 0 || rbDuznosti("podrucje@0") != 0 || rbDuznosti("podrucje@4") != 3 || osnovaKartice("ustave@2") != "ustave" {
		t.Error("oznaka kartice dužnosti")
	}
}
