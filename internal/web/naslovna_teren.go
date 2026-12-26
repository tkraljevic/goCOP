package web

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/service"
)

// Naslovna vodočuvara (Odluke (31. 10. i 1. 11. 2026.)): traka faze
// vlastitog područja, gumbi „Nova prijava” i „Nazovi”, dnevni list, zadaci
// rukovoditelja, moje letve i vrijeme. Na računalu iste kartice kao na
// mobitelu, u dva stupca na sredini.

// Kartice vodočuvara
const (
	kDnevniList = "dnevni-list"
	kZadaci     = "zadaci"
	kMojeLetve  = "moje-letve"
)

// terenskaDuznosti su valjane dužnosti vodočuvara osobe, redom kako su
// upisane; vodočuvar može čuvati dionice u više branjenih područja
func terenskaDuznosti(u *models.User, sad time.Time) []models.Duty {
	var out []models.Duty
	for _, d := range models.VazecaZaduzenja(u.Duties, sad) {
		if d.Role == models.RoleWaterGuard && d.AreaID != nil && d.SectorID != nil {
			out = append(out, d)
		}
	}
	return out
}

// terenskaDuznost je prva valjana dužnost vodočuvara osobe; nil kad je nema
func terenskaDuznost(u *models.User, sad time.Time) *models.Duty {
	if ds := terenskaDuznosti(u, sad); len(ds) > 0 {
		return &ds[0]
	}
	return nil
}

// naslovnaVodocuvara puni traku, gumbe i osobe za poziv vodočuvara. Traka
// i izbor „Nazovi” idu po svim njegovim područjima, najviši stadij prvi.
func (h *DashboardHandler) naslovnaVodocuvara(r *http.Request, data *DashboardViewData, sad time.Time) {
	ds := terenskaDuznosti(data.CurrentUser, sad)
	if len(ds) == 0 {
		return
	}
	data.Teren = true
	data.Akcije = []GumbNaslovne{{Tekst: "Nova prijava", URL: "/prijave/nova", Glavni: true}}
	var poredak []int
	data.Traka, poredak = h.trakaVodocuvara(r.Context(), ds)
	data.Nazovi = h.osobeZaPoziv(poRedu(ds, poredak), data.Stanja, sad)
}

// trakaZaPodrucje je traka stanja obrane područja iz akata; nil dok akti
// nisu spojeni
func (h *DashboardHandler) trakaZaPodrucje(ctx context.Context, area int, sektor string) *TrakaNaslovne {
	t, _ := h.trakaVodocuvara(ctx, []models.Duty{{AreaID: &area, SectorID: &sektor}})
	return t
}

// stanjaSektora su stanja i dionice jednog sektora i vlastita područja u njemu
type stanjaSektora struct {
	sektor   string
	stanja   map[string]models.StanjeObrane
	dionice  []models.Section
	podrucja []int
}

// trakaNeprocitana stoji umjesto trake kad se akti ne daju pročitati: bez nje
// se ne vidi razlika prema danu bez obrane.
func trakaNeprocitana() *TrakaNaslovne {
	return &TrakaNaslovne{Tekst: "Stanje obrane trenutačno se ne da pročitati.", Ikona: "triangle-alert"}
}

// trakaVodocuvara je traka za sva područja dužnosti i redoslijed područja
// na njoj; nil dok akti nisu dostupni
func (h *DashboardHandler) trakaVodocuvara(ctx context.Context, ds []models.Duty) (*TrakaNaslovne, []int) {
	if h.izvori.StanjaSektora == nil {
		return nil, nil
	}
	var ss []stanjaSektora
	vidjeno := map[int]bool{}
	for _, d := range ds {
		i := slices.IndexFunc(ss, func(s stanjaSektora) bool { return s.sektor == *d.SectorID })
		if i < 0 {
			stanja, dionice, err := h.izvori.StanjaSektora(ctx, *d.SectorID)
			if err != nil {
				log.Printf("naslovna: traka stanja obrane, sektor %s: %v", *d.SectorID, err)
				return trakaNeprocitana(), nil
			}
			ss, i = append(ss, stanjaSektora{sektor: *d.SectorID, stanja: stanja, dionice: dionice}), len(ss)
		}
		if !vidjeno[*d.AreaID] {
			vidjeno[*d.AreaID] = true
			ss[i].podrucja = append(ss[i].podrucja, *d.AreaID)
		}
	}
	return trakaSektora(ss)
}

// trakaPodrucja: „BP 16: preventivna obrana · Sektor B: pripremno stanje na
// BP 34 od 06:15”. Traka ima boju faze vlastitog područja; o ostatku
// sektora piše samo najviši stupanj (Odluke (31. 10. 2026.)).
func trakaPodrucja(area int, sektor string, stanja map[string]models.StanjeObrane, dionice []models.Section) *TrakaNaslovne {
	t, _ := trakaSektora([]stanjaSektora{{sektor: sektor, stanja: stanja, dionice: dionice, podrucja: []int{area}}})
	return t
}

// fazaNaTraci je najviši stupanj jednog vlastitog područja
type fazaNaTraci struct {
	area int
	faza models.AktivniStadij
}

// trakaSektora: svako vlastito područje kao u traci jednog područja,
// najviši stupanj prvi, a boja je njegova. Ostatak sektora dolazi na kraj
// kad je ondje viši stupanj nego na vlastitim područjima tog sektora.
// Vraća i područja redom kojim su na traci.
func trakaSektora(ss []stanjaSektora) (*TrakaNaslovne, []int) {
	vlastito := map[int]bool{}
	var faze []fazaNaTraci
	for _, s := range ss {
		for _, a := range s.podrucja {
			vlastito[a] = true
			faze = append(faze, fazaNaTraci{a, fazaPodrucja(a, s.stanja, s.dionice)})
		}
	}
	slices.SortStableFunc(faze, func(a, b fazaNaTraci) int { return b.faza.Stupanj.Severity() - a.faza.Stupanj.Severity() })
	t := &TrakaNaslovne{}
	dijelovi, poredak := make([]string, 0, len(faze)+len(ss)), make([]int, 0, len(faze))
	for _, f := range faze {
		dijelovi, poredak = append(dijelovi, tekstPodrucja(f)), append(poredak, f.area)
	}
	if len(faze) > 0 && faze[0].faza.Stupanj.InForce() {
		t.Razred = faze[0].faza.Stupanj.PillClass()
	}
	for _, s := range ss {
		najvisaVlastita := 0
		for _, f := range faze {
			if slices.Contains(s.podrucja, f.area) {
				najvisaVlastita = max(najvisaVlastita, f.faza.Stupanj.Severity())
			}
		}
		if drugo, drugoBP := najvisaFazaIzvan(vlastito, s.stanja, s.dionice); drugo.Stupanj.Severity() > najvisaVlastita {
			dijelovi = append(dijelovi, fmt.Sprintf("Sektor %s: %s na BP %d od %s", s.sektor, strings.ToLower(drugo.Stupanj.Label()), drugoBP, odKadFaze(drugo.Od)))
		}
	}
	t.Tekst = strings.Join(dijelovi, " · ")
	return t, poredak
}

// tekstPodrucja: „BP 16: redovna obrana od 06:15” ili „BP 16: preventivna obrana”
func tekstPodrucja(f fazaNaTraci) string {
	if f.faza.Stupanj.InForce() {
		return fmt.Sprintf("BP %d: %s od %s", f.area, strings.ToLower(f.faza.Stupanj.Label()), odKadFaze(f.faza.Od))
	}
	return fmt.Sprintf("BP %d: preventivna obrana", f.area)
}

// najvisaFazaDrugdje je najviši stupanj obrane na dionicama sektora izvan
// područja i područje na kojem je
func najvisaFazaDrugdje(area int, stanja map[string]models.StanjeObrane, dionice []models.Section) (models.AktivniStadij, int) {
	return najvisaFazaIzvan(map[int]bool{area: true}, stanja, dionice)
}

// najvisaFazaIzvan je najviši stupanj obrane na dionicama sektora izvan
// vlastitih područja i područje na kojem je
func najvisaFazaIzvan(vlastito map[int]bool, stanja map[string]models.StanjeObrane, dionice []models.Section) (models.AktivniStadij, int) {
	drugo, drugoBP := models.AktivniStadij{}, 0
	for _, d := range dionice {
		if v := stanja[d.Code].Vrh(); !vlastito[d.AreaID] && v.Stupanj.Severity() > drugo.Stupanj.Severity() {
			drugo, drugoBP = v, d.AreaID
		}
	}
	return drugo, drugoBP
}

// poRedu su dužnosti poredane po područjima kako su na traci; bez trake
// ostaju kako su upisane
func poRedu(ds []models.Duty, poredak []int) []models.Duty {
	out := slices.Clone(ds)
	mjesto := func(d models.Duty) int {
		if i := slices.Index(poredak, *d.AreaID); i >= 0 {
			return i
		}
		return len(poredak)
	}
	slices.SortStableFunc(out, func(a, b models.Duty) int { return mjesto(a) - mjesto(b) })
	return out
}

// odKadFaze: „06:15” za danas, inače „30. 10.”
func odKadFaze(t time.Time) string {
	lt, sad := t.In(models.Zagreb), time.Now().In(models.Zagreb)
	if lt.Format("2006-01-02") == sad.Format("2006-01-02") {
		return lt.Format("15:04")
	}
	return fmt.Sprintf("%d. %d.", lt.Day(), int(lt.Month()))
}

// funkcijePoziva su uloge koje vodočuvar zove, redom, s funkcijom kako
// piše u izboru
var funkcijePoziva = []struct {
	uloga    models.Role
	funkcija string
	podrucje bool // uloga na području vodočuvara (inače na sektoru)
}{
	{models.RoleAreaLeader, "rukovoditelj BP %d", true},
	{models.RoleAreaDeputy, "zamjenik rukovoditelja BP %d", true},
	{models.RoleSectionLeader, "rukovoditelj dionice %s", true},
	{models.RoleSectionDeputy, "zamjenik rukovoditelja dionice %s", true},
	{models.RoleCopLeader, "voditelj COP-a, Sektor %s", false},
}

// osobeZaPoziv: dežurni samo dok dežurstvo stvarno traje, a uvijek
// rukovoditelji područja i dionica vodočuvara i voditelj COP-a (Odluke
// (1. 11. 2026.)). Za vodočuvara u više područja prvo dežurni svakog
// sektora, pa rukovoditelji redom po dužnostima; svaka osoba jednom.
func (h *DashboardHandler) osobeZaPoziv(ds []models.Duty, stanja []service.StanjeObrane, sad time.Time) []OsobaZaPoziv {
	if h.izvori.Osobe == nil {
		return nil
	}
	vidjen := map[string]bool{}
	var out []OsobaZaPoziv
	var sektori []string
	for _, d := range ds {
		if !slices.Contains(sektori, *d.SectorID) {
			sektori = append(sektori, *d.SectorID)
			out = append(out, h.dezurniUIzboru(*d.SectorID, stanja, sad, vidjen)...)
		}
	}
	for _, d := range ds {
		out = append(out, h.rukovoditeljiUIzboru(d, sad, vidjen)...)
	}
	return out
}

// dezurniUIzboru je dežurni sektora dok dežurstvo traje
func (h *DashboardHandler) dezurniUIzboru(sektor string, stanja []service.StanjeObrane, sad time.Time, vidjen map[string]bool) []OsobaZaPoziv {
	for _, st := range stanja {
		if st.Sektor == sektor && st.Dnevnik != nil && st.Dnevnik.NetkoDezura() && DezurstvoTraje(st.Stadij, sad) {
			vidjen[st.Dnevnik.DezurniID] = true
			return h.dezurni(sektor, st.Dnevnik.DezurniID)
		}
	}
	return nil
}

// rukovoditeljiUIzboru su rukovoditelji područja i dionica vodočuvara i
// voditelj COP-a, svaka osoba jednom
func (h *DashboardHandler) rukovoditeljiUIzboru(d models.Duty, sad time.Time, vidjen map[string]bool) []OsobaZaPoziv {
	var out []OsobaZaPoziv
	for _, f := range funkcijePoziva {
		area := 0
		if f.podrucje {
			area = *d.AreaID
		}
		osobe, _ := h.izvori.Osobe(*d.SectorID, area, f.uloga) // bez imenika izbor ostane kraći
		for _, o := range osobe {
			if p, ima := osobaZaPoziv(o, f.uloga, f.funkcija, d, sad); ima && !vidjen[o.ID.String()] {
				vidjen[o.ID.String()] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// dezurni je dežurni operater sektora po oznaci iz dnevnika COP-a
func (h *DashboardHandler) dezurni(sektor, id string) []OsobaZaPoziv {
	osobe, _ := h.izvori.Osobe(sektor, 0, models.RoleOperator) // bez imenika dežurnog nema u izboru
	for _, o := range osobe {
		if o.ID.String() == id {
			return []OsobaZaPoziv{{Ime: o.FullName, Funkcija: "dežurni u COP-u, Sektor " + sektor, Broj: brojZaPoziv(o)}}
		}
	}
	return nil
}

// osobaZaPoziv je osoba s ulogom kao stavka izbora. Gleda se samo njezina
// dužnost na području vodočuvara (voditelj COP-a na sektoru), pa uz ime
// stoji dionica tog područja. Rukovoditelj dionice ulazi samo ako vodi
// dionicu koju vodočuvar čuva; vodočuvar bez upisanih dionica čuva cijelo
// područje (Odluke (1. 11. 2026.)).
func osobaZaPoziv(o models.User, uloga models.Role, funkcija string, vod models.Duty, sad time.Time) (OsobaZaPoziv, bool) {
	for _, d := range models.VazecaZaduzenja(o.Duties, sad) {
		if d.Role != uloga {
			continue
		}
		switch uloga {
		case models.RoleCopLeader:
			if d.SectorID == nil || *d.SectorID == *vod.SectorID {
				return OsobaZaPoziv{Ime: o.FullName, Funkcija: fmt.Sprintf(funkcija, *vod.SectorID), Broj: brojZaPoziv(o)}, true
			}
		case models.RoleSectionLeader, models.RoleSectionDeputy:
			if zajednicka := zajednickaDionica(d, vod); zajednicka != "" && istoPodrucje(d, vod) {
				return OsobaZaPoziv{Ime: o.FullName, Funkcija: fmt.Sprintf(funkcija, zajednicka), Broj: brojZaPoziv(o)}, true
			}
		default:
			if istoPodrucje(d, vod) {
				return OsobaZaPoziv{Ime: o.FullName, Funkcija: fmt.Sprintf(funkcija, *vod.AreaID), Broj: brojZaPoziv(o)}, true
			}
		}
	}
	return OsobaZaPoziv{}, false
}

// istoPodrucje javlja je li dužnost na području dužnosti vodočuvara
func istoPodrucje(d, vod models.Duty) bool {
	return d.AreaID != nil && *d.AreaID == *vod.AreaID
}

// zajednickaDionica je prva dionica rukovoditelja koju čuva i vodočuvar;
// vodočuvar bez popisa dionica čuva cijelo područje
func zajednickaDionica(ruk, vod models.Duty) string {
	njegove := vod.Dionice()
	for _, x := range ruk.Dionice() {
		if len(njegove) == 0 || slices.Contains(njegove, x) {
			return x
		}
	}
	return ""
}

// brojZaPoziv: mobitel, a bez njega telefon u uredu
func brojZaPoziv(u models.User) string {
	for _, b := range []string{u.MobilePhone, u.Phone} {
		if b = strings.TrimSpace(b); b != "" && !strings.EqualFold(b, "N/A") {
			return b
		}
	}
	return ""
}

// DezurstvoTraje: dežura se od prvog stupnja, samo drukčije. Pripremno
// stanje: radnim danom od 7 do 15 h; redovna obrana od 7 do 19 h;
// izvanredna obrana i izvanredno stanje cijeli dan. U preventivnoj obrani
// dežurnog nema (Odluke (1. 11. 2026.)).
func DezurstvoTraje(stadij models.DefensePhase, t time.Time) bool {
	sat := t.In(models.Zagreb).Hour()
	switch stadij {
	case models.PhasePrep:
		dan := t.In(models.Zagreb).Weekday()
		return dan != time.Saturday && dan != time.Sunday && sat >= 7 && sat < 15
	case models.PhaseRegular:
		return sat >= 7 && sat < 19
	case models.PhaseEmergency, models.PhaseState:
		return true
	}
	return false
}

// karticaDnevnogLista: je li današnji list otvoren i predan, i gumb za njega.
// „Moja knjiga” vodi na sve listove: Dokumente terenske uloge zadano ne
// vide, pa vodočuvaru bez nje do ranijih listova ne vodi nijedna poveznica.
func karticaDnevnogLista(l *models.VodocuvarskiList, sad time.Time) KarticaNaslovne {
	k := KarticaNaslovne{ID: kDnevniList, Naslov: "Dnevni list · " + danUTjednu(sad)}
	k.Gumbi = []GumbNaslovne{{Tekst: "Otvori list", URL: "/vodocuvar/dan", Glavni: true}, {Tekst: "Moja knjiga", URL: "/vodocuvar"}}
	switch {
	case l == nil:
		k.Tekst = "Danas još nije otvoren."
	case l.Predan():
		k.Tekst = "Predan u " + l.PredanoAt.In(models.Zagreb).Format("15:04") + "."
	default:
		k.Tekst = "Otvoren u " + l.CreatedAt.In(models.Zagreb).Format("15:04") + " · još nije predan"
	}
	if l != nil && l.ID != "" {
		k.Gumbi = append(k.Gumbi, GumbNaslovne{Tekst: "Ispiši list", URL: "/vodocuvar/" + l.ID + "/list.pdf", SamoSiroko: true})
	}
	return k
}

// danUTjednu: „ned 2. 11.”
func danUTjednu(t time.Time) string {
	lt := t.In(models.Zagreb)
	return fmt.Sprintf("%s %d. %d.", daniUTjednu[lt.Weekday()], lt.Day(), int(lt.Month()))
}

// karticaZadataka: otvoreni zadaci rukovoditelja, najstariji prvi. Zadatak
// se označi obavljenim na listu, uz opis što je obavljeno, pa redak vodi
// na današnji list.
func karticaZadataka(zadaci []models.Zadatak, sad time.Time) KarticaNaslovne {
	k := KarticaNaslovne{ID: kZadaci, Naslov: "Zadaci rukovoditelja", URL: "/vodocuvar/dan"}
	var otvoreni []models.Zadatak
	for _, z := range zadaci {
		if z.Otvoren() {
			otvoreni = append(otvoreni, z)
		}
	}
	slices.SortFunc(otvoreni, func(a, b models.Zadatak) int { return a.ZadanoAt.Compare(b.ZadanoAt) })
	for _, z := range otvoreni {
		k.Redovi = append(k.Redovi, RedakKartice{Ikona: "clipboard-list", Glavno: z.Tekst, Sporedno: z.Zadao + " · " + kadNaslovne(z.ZadanoAt, sad), URL: "/vodocuvar/dan"})
	}
	k.Broj = len(k.Redovi)
	if k.Broj == 0 {
		k.Prazno = &PraznaKartica{Vrsta: PraznoGotovo, Tekst: "Nema otvorenih zadataka."}
	}
	return k
}

// mojeLetve: letve koje vodočuvar redovito očitava, s današnjim
// vodostajem ili gumbom „Upiši”
func (h *DashboardHandler) mojeLetve(ctx context.Context, perms *models.UserPermissions, sad time.Time) KarticaNaslovne {
	if h.izvori.Teren == nil {
		return nedostupna(kMojeLetve, "Letve trenutačno nisu dostupne.")
	}
	fo, err := h.izvori.Teren(ctx, perms, &perms.User)
	if err != nil || fo == nil {
		return nedostupna(kMojeLetve, "Letve trenutačno nisu dostupne.")
	}
	k := karticaMojihLetava(fo.Mine, sad)
	dodajNeprocitanoKartici(&k, fo.PorukaNeprocitanog())
	k.URL = ocitanjaPodrucja(fo.Area)
	return k
}

// dodajNeprocitanoKartici stavlja poruku o nepročitanom dijelu terenskog
// pogleda iznad popisa, a kad je popis prazan umjesto „nema” javlja da se
// podaci nisu dali pročitati.
func dodajNeprocitanoKartici(k *KarticaNaslovne, poruka string) {
	if poruka == "" {
		return
	}
	if len(k.Redovi) == 0 {
		k.Prazno = &PraznaKartica{Vrsta: PraznoNedostupno, Tekst: poruka}
		return
	}
	k.Tekst = poruka
}

// ocitanjaPodrucja su Očitanja sužena na područje terenskog pogleda; stranica
// Teren je ukinuta (Odluke (14. 11. 2026.))
func ocitanjaPodrucja(a *models.Area) string {
	if a == nil {
		return "/readings"
	}
	return fmt.Sprintf("/readings?area=%d", a.ID)
}

// karticaMojihLetava: očitana letva s vodostajem i vremenom, ostale s gumbom
// „Upiši” koji se vraća na Naslovnu, i kad se ne zna je li danas očitana
func karticaMojihLetava(letve []models.GaugeSummary, sad time.Time) KarticaNaslovne {
	k := glavaKartice(kMojeLetve)
	for _, g := range letve {
		r := RedakKartice{Ikona: "ruler", Glavno: g.Name, URL: g.URL, Gumb: &GumbNaslovne{Tekst: "Upiši", URL: g.NewURL + "&back=/"}}
		switch {
		case g.Danas != nil:
			r.Gumb = nil
			r.Sporedno = "upisano " + kadNaslovne(g.Danas.MeasuredAt, sad)
			if o := strings.TrimSpace(g.Danas.Observer); o != "" {
				r.Sporedno += " · " + o
			}
			r.Vrijednost = vrijednostDanas(g.Danas)
		case g.DanasNepoznato:
			r.Sporedno = "ne zna se je li danas očitana"
		default:
			r.Sporedno = "danas još nije očitana"
		}
		k.Redovi = append(k.Redovi, r)
	}
	if len(k.Redovi) == 0 {
		k.Prazno = &PraznaKartica{Vrsta: PraznoCeka, Tekst: "Još nema letava koje redovito očitavaš. Sve letve područja su u Očitanjima."}
	}
	return k
}
