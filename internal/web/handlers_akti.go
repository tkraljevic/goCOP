package web

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/poslovi"
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/vektorskakarta"
)

// Akti: rješenja i obavijesti o stupnju obrane. Sastave se po vodomjeru,
// ovjere u programu, ispišu kao PDF; ovjerene vide svi.

type AktiHandler struct {
	akti                                         func() *service.AktService
	users                                        *service.UserService
	stations                                     *service.StationService
	tmplPopis, tmplForm, tmplAkt, tmplPrimatelji *template.Template
	tmplSpranca                                  *template.Template
	postavkeCvora                                izvorPostavki // gocop.toml na stranici Karte (obična karta)
	tmplPosta, tmplPostaAdmin                    *template.Template
	tmplPIN                                      *template.Template // Prijava izvana (PIN)
	tmplSanducic, tmplPismo, tmplNovoPismo       *template.Template
	tmplImenik                                   *template.Template
	poslovi                                      *poslovi.Registar
	tmplPotpis                                   *template.Template
	tmplZig                                      *template.Template
	tmplOpcije                                   *template.Template
	tmplTema                                     *template.Template
	tmplKarte                                    *template.Template
	peers                                        *peers.Service // paketi karte
	// prijenos je prijenos karte bez interneta ovog računala (goCOP ga
	// napravi i prijavi razmjeni, main.go); nil dok se ne spoji, a funkcija
	// smije vratiti nil
	prijenos func() *vektorskakarta.Prijenos
	// drugiKorak daje drugi korak prijave izvana (račun koji šalje PIN,
	// sklopka); nil dok se ne spoji
	drugiKorak func() *service.DrugiKorak
	// ocitanja upisuju rukom upisan vodostaj akta i u Očitanja letve
	ocitanja *service.ReadingService
}

// SetOcitanja daje rukovatelju servis očitanja, da rukom upisan vodostaj
// akta postane i očitanje letve
func (h *AktiHandler) SetOcitanja(o *service.ReadingService) { h.ocitanja = o }

// SetSpranca daje rukovatelju predložak stranice špranče
func (h *AktiHandler) SetSpranca(t *template.Template) { h.tmplSpranca = t }

func NewAktiHandler(akti func() *service.AktService, users *service.UserService, stations *service.StationService,
	popis, form, akt, primatelji *template.Template) *AktiHandler {
	return &AktiHandler{akti: akti, users: users, stations: stations, tmplPopis: popis, tmplForm: form, tmplAkt: akt, tmplPrimatelji: primatelji}
}

// PapirAkta je sve što treba predlošku papira akta (akt_papir.html)
type PapirAkta struct {
	Akt       *models.Akt
	Sektor    *models.Sector
	Podrucje  *models.Area
	Zaglavlje *ZaglavljeAkta
}

// Papir vraća podatke za papir akta na stranici jednog akta. Zaglavlje se
// bira kao u PDF-u (memorandumAkta), pa zaslon pokazuje isto što primatelj
// dobije.
func (d AktiPageData) Papir() PapirAkta {
	m := memorandumAkta(d.Akt, models.Terms(), UstrojAkta{Sektor: d.Sektor, Podrucje: d.Podrucje, Ovjeritelj: d.Ovjeritelj})
	return PapirAkta{Akt: d.Akt, Sektor: d.Sektor, Podrucje: d.Podrucje, Zaglavlje: zaglavljeZaZaslon(models.Terms(), m)}
}

// AktiPageData je stranica popisa, obrasca ili jednog akta
type AktiPageData struct {
	CurrentUser *models.User
	Permissions *models.UserPermissions

	Akti      []models.Akt
	Akt       *models.Akt
	Filtar    repository.FiltarAkata
	Sektori   []models.Sector
	Podrucja  []models.Area
	Godine    []int
	Stupnjevi []models.DefensePhase
	Obrana    []ObranaSektora // način rada po sektoru: aktivna (otvoren dnevnik COP-a) ili preventivna
	// SmijeSastavljati: osoba sastavlja nacrte akata u nekom sektoru, pa joj
	// se nudi „Novi akt” (Odluke (8. 10. 2026.), pitanje 18)
	SmijeSastavljati bool
	// Preventivna je sektor letve kad je u preventivnoj obrani: umjesto
	// obrasca stoji poruka, a OtvaraDnevnik daje gumb za dnevnik COP-a
	Preventivna   string
	OtvaraDnevnik bool
	// popis: čipovi sektora i stanja i rečenica trake o sukobu oznaka
	CipoviSektora []CipPopisa
	CipoviStanja  []CipPopisa
	SukobNaPopisu string

	// obrazac
	Station *models.Station
	Stanice []models.Station
	Dionice []models.Section
	// Dijelovi su dijelovi dionica letve s retkom za akt, po šifri dionice
	Dijelovi map[string][]service.DioAkta
	Zadnje   *models.Reading
	Ocitanja []service.OcitanjeZaAkt // za izbor očitanja na koje se akt poziva, sa stanjem kvara uređaja
	ZaPrekid []models.Akt            // ovjereni akti o uspostavi po vodomjeru, za prekid
	// Izbor je izbor očitanja sa zadanim (service.IzborAkta); IzborUcitan
	// kaže da se dao pročitati
	Izbor       service.IzborAkta
	IzborUcitan bool
	Tendencije  []struct{ Kod, Naziv string }
	LocalValue  string
	// VrijediUpisan: „Vrijedi od” je došao s adresom (povratak s pitanjem ili
	// promjena letve), pa ga i nova letva nosi dalje
	VrijediUpisan bool
	Radnja        string
	Stupanj       models.DefensePhase
	// TraziPotvrduVrijedi: nacrt je odbijen jer „Vrijedi od” traži izričitu
	// potvrdu (Odluke (8. 10. 2026.), pitanje 17); obrazac je nudi
	TraziPotvrduVrijedi bool
	// Unos je ono što je osoba upisala prije pitanja; obrazac ga zadrži
	Unos          UnosObrasca
	OznakaObrasca OznakaObrasca

	// jedan akt
	Sektor   *models.Sector
	Podrucje *models.Area
	// Ovjeritelj je onaj tko je akt područja ovjerio u zamjeni; po njemu
	// se bira zaglavlje
	Ovjeritelj          *models.User
	SmijeOvjeriti       bool
	SmijeObrisati       bool
	SmijeObrisatiTrajno bool   // ovjeren akt, uz uključenu opciju
	SmijePonistiti      bool   // ovjeren akt: autor ili tko ga smije ovjeriti
	SmijeZamijenitiSken bool   // ovjeren akt sa skenom: tko ga smije ovjeriti
	Potpis              string // stanje elektroničkog potpisa: VRIJEDI, NE_VRIJEDI, NEMA
	SmijePripremiti     bool
	// SmijeUreditiNacrt: ispraviti tekst i ponovno složiti primatelje smije
	// samo autor nacrta dok smije sastavljati (pitanje 18)
	SmijeUreditiNacrt bool
	MoguPotpisati     []models.User // za izbor potpisnika uz sken
	Slanje            *SlanjeData   // slanje izvornika primateljima "na znanje"
	// IzvornikNijeOvdje: ovjeren akt ima izvornik, a PDF još nije stigao na
	// ovo računalo, pa stranica ne nudi ni PDF ni slanje
	IzvornikNijeOvdje bool
	Upozorenja        []string
	// Nedovrseno su koraci nakon ovjere ili poništenja akta koji nisu
	// uspjeli (dnevnici, povijest obrane, PDF izvornika)
	Nedovrseno []string
	// NijeUzet su razlozi, po dionici, zbog kojih ovjeren akt nije uzet u
	// obzir u stanju obrane
	NijeUzet []models.GreskaSlijeda

	// StornoOdbijen je poruka odbijenog poništenja, RazlogStorna razlog koji
	// je osoba upisala, a KasnijiAkt akt koji treba najprije poništiti (crtež 4h)
	StornoOdbijen string
	RazlogStorna  string
	KasnijiAkt    *models.Akt
	// Prekidljivi su akti popisa uz koje se nudi „Prekini”, a SmijePrekinuti
	// to isto za stranicu akta (AktService.Prekidljivi)
	Prekidljivi    map[string]bool
	SmijePrekinuti bool

	// Sukobi oznaka (Odluke (8. 10. 2026.), pitanje 4): u popisu po ID-u
	// akta, a na stranici akta njegov sukob i smije li ga osoba riješiti
	Sukobi              map[string]models.SukobOznake
	Sukob               models.SukobOznake
	SmijeRijesitiOznaku bool
	// PotpisiOvjera su stanja elektroničkog potpisa drugih ovjera akta
	// (isti nacrt ovjeren i na drugom čvoru), po kodu ovjere
	PotpisiOvjera map[string]string
	// Pregled je popis primatelja nacrta složen iznova, kakav bi akt dobio
	// ovjerom (Odluke (8. 10. 2026.), pitanje 19); nil za ovjeren akt i za
	// onoga tko s nacrtom ne radi
	Pregled *service.PregledPrimatelja
	// PopisSaPapira su primatelji iz nacrta kako stoje na ispisu, uz polje za
	// sken; OtisakPopisa je otisak tog popisa (service.OtisakPopisaNacrta)
	PopisSaPapira []PrimateljSaPapira
	OtisakPopisa  string
	// PitanjeVrijedi je pitanje uz „Vrijedi od” izvan uobičajenog raspona
	// koje ovjera nacrta postavlja (pitanje 17); prazno kad potvrda ne treba
	PitanjeVrijedi string
	// PitanjeKvara je pitanje uz vodostaj nacrta s mjernog uređaja koji je
	// označen kao pokvaren (service.PitanjeKvaraZaOvjeru); prazno kad ga
	// nema. SmijeZamijenitiVodostaj: osoba je sastavila nacrt i smije ga
	// zamijeniti, a Ocitanja su očitanja za izbor. Ostalima piše
	// TkoMijenjaVodostaj, a SmijeNoviNacrt da mogu sastaviti nov nacrt.
	PitanjeKvara            string
	SmijeZamijenitiVodostaj bool
	// RucniVodostaj je polje za rukom upisan vodostaj na letvi koja smije
	// primiti kotu; na ostalima je prazno, a polje je u cm
	RucniVodostaj      PoljeVodostaja
	TkoMijenjaVodostaj string
	SmijeNoviNacrt     bool

	// špranca
	Spranca              models.Spranca
	Zadana               models.Spranca
	SprancaNijeProcitana bool

	// registar primatelja
	Primatelji   []models.Primatelj
	Skupine      []string
	SektorID     string
	SmijeUrediti bool

	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

func (h *AktiHandler) base(r *http.Request) (*models.User, *models.UserPermissions, AktiPageData) {
	u, _ := r.Context().Value(contextKeyUser).(*models.User)
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	q := r.URL.Query()
	data := AktiPageData{CurrentUser: u, Permissions: perms, SuccessMessage: q.Get("success"), ErrorMessage: q.Get("error"),
		ActiveNav: "journals", ViewAsBanner: viewBanner(r), Stupnjevi: models.StupnjeviAkta, Skupine: models.SkupinePrimatelja,
		SmijeSastavljati: service.SastavljaNacrte(perms)}
	data.Sektori, _ = h.users.ListSectors()
	if s := h.akti(); s != nil && perms != nil {
		for _, sk := range data.Sektori {
			if sk.ID == "DIREKCIJA" || !(perms.IsGlobalAdmin || perms.AllowedSectors[sk.ID] || perms.AdminSectors[sk.ID] || sektorPodrucja(perms, sk.ID)) {
				continue
			}
			j, err := s.AktivnaObrana(r.Context(), sk.ID)
			data.Obrana = append(data.Obrana, ObranaSektora{
				Sektor: sk.ID, Centar: sk.CenterCop, Dnevnik: j, Greska: err != nil,
				OtvaraDnevnik: service.OtvaraDnevnikCOP(perms, sk.ID),
				VidiDnevnik:   vidiDnevnikCOP(perms),
			})
		}
	}
	return u, perms, data
}

func (h *AktiHandler) svc(w http.ResponseWriter) *service.AktService {
	s := h.akti()
	if s == nil {
		http.Error(w, "akti nisu dostupni", http.StatusServiceUnavailable)
	}
	return s
}

// ShowPopis je popis akata s filtrima i pretragom
func (h *AktiHandler) ShowPopis(w http.ResponseWriter, r *http.Request) {
	_, perms, data := h.base(r)
	s := h.svc(w)
	if s == nil {
		return
	}
	q := r.URL.Query()
	f := repository.FiltarAkata{Sektor: q.Get("sektor"), Radnja: q.Get("radnja"), Status: q.Get("status"), Trazi: strings.TrimSpace(q.Get("q")), Limit: 500}
	f.AreaID, _ = strconv.Atoi(q.Get("podrucje"))
	f.Godina, _ = strconv.Atoi(q.Get("godina"))
	f.Stupanj = models.DefensePhase(q.Get("stupanj"))
	if f.Sektor == "" && jedanSektorRada(perms) {
		f.Sektor = perms.SektoriRada()[0]
	}
	data.Filtar = f
	data.Podrucja, _ = h.users.ListAreas(f.Sektor)
	akti, err := s.List(r.Context(), perms, f)
	if err != nil {
		data.ErrorMessage = err.Error()
	}
	data.Akti = akti
	data.Prekidljivi = prekidljivi(r, s, perms, akti)
	h.sukobiOznaka(r.Context(), s, &data)
	izborPopisa(&data, perms, q)
	g := time.Now().In(models.Zagreb).Year()
	for y := g; y >= g-5; y-- {
		data.Godine = append(data.Godine, y)
	}
	if err := h.tmplPopis.ExecuteTemplate(w, "akti.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// sukobiOznaka upisuje u stranicu sukobe oznaka akata; kad se ne daju
// provjeriti, to piše na stranici
func (h *AktiHandler) sukobiOznaka(ctx context.Context, s *service.AktService, data *AktiPageData) {
	sukobi, err := s.SukobiOznaka(ctx)
	data.Sukobi = sukobi
	data.ErrorMessage = uzGresku(data.ErrorMessage, "Akti s istom oznakom nisu provjereni", err)
}

// uzGresku dodaje poruci stranice grešku koja nije spriječila prikaz
func uzGresku(poruka, sto string, err error) string {
	if err == nil {
		return poruka
	}
	return strings.TrimSpace(poruka + " " + sto + ": " + err.Error())
}

// ShowForm je obrazac za novi akt: vodomjer, radnja, stupanj, vrijeme.
// Otvara se samo onome tko sastavlja nacrte (Odluke (8. 10. 2026.), pitanje
// 18, i Odluke (11. 12. 2026.)); drugoga vraća na popis akata s
// objašnjenjem.
func (h *AktiHandler) ShowForm(w http.ResponseWriter, r *http.Request) {
	_, perms, data := h.base(r)
	if h.svc(w) == nil {
		return
	}
	if !data.SmijeSastavljati {
		redirectWith(w, r, "/akti", "error", "Nacrt akta o stadiju obrane sastavlja Centar obrane od poplava: voditelj centra, njegov zamjenik ili dežurni operater. Akt branjenog područja sastavlja i rukovoditelj tog područja ili njegov zamjenik.")
		return
	}
	q := r.URL.Query()
	obrazacRadnje(q, &data)
	obrazacVrijedi(q, &data)
	data.Unos = unosObrasca(q)
	data.OznakaObrasca = novaOznakaObrasca(r)
	h.letvaObrasca(r.Context(), q.Get("station"), &data)
	data.RucniVodostaj = h.rucniVodostajAkta(r.Context(), data.Station, data.Unos.RucniCm, data.Unos.RucnaJed)
	pocetneDionice(r.Context(), h.akti(), q.Get("umjesto"), &data)
	podrucjaSastavljaca(perms, &data)
	preventivnaObrana(r.Context(), h.akti(), perms, &data)
	data.Stanice = h.letveZaAkt(r.Context(), perms, data.Stupanj, data.Station)
	if err := h.tmplForm.ExecuteTemplate(w, "akt_form.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// preventivnaObrana: kad je sektor letve u preventivnoj obrani, obrazac akta
// se ne nudi, nego poruka i gumb „Otvori dnevnik COP-a” onome tko ga smije
// otvoriti (Odluke (6. 11. 2026.)). Sektor se čita iz dionica letve.
func preventivnaObrana(ctx context.Context, s *service.AktService, perms *models.UserPermissions, data *AktiPageData) {
	if data.Station == nil || len(data.Dionice) == 0 {
		return
	}
	if sektor := data.Dionice[0].SectorID; s.UPreventivnoj(ctx, sektor) {
		data.Preventivna, data.OtvaraDnevnik = sektor, service.OtvaraDnevnikCOP(perms, sektor)
	}
}

// obrazacRadnje upisuje u obrazac radnju i stupanj iz adrese; zadano je
// uspostava pripremnog stanja
func obrazacRadnje(q url.Values, data *AktiPageData) {
	data.Radnja = q.Get("radnja")
	if data.Radnja == "" {
		data.Radnja = models.AktUspostava
	}
	data.Stupanj = models.DefensePhase(q.Get("stupanj"))
	if data.Stupanj == "" {
		data.Stupanj = models.PhasePrep
	}
}

// letvaObrasca učitava izabranu letvu i sve što obrazac o njoj pokazuje:
// dionice, zadnje očitanje, očitanja za izbor i akte za prekid
func (h *AktiHandler) letvaObrasca(ctx context.Context, id string, data *AktiPageData) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return
	}
	st, err := h.stations.GetStation(ctx, uid)
	if err != nil || st == nil {
		return
	}
	data.Station = st
	data.Dionice = h.dioniceLetve(ctx, st)
	s := h.akti()
	if s == nil {
		return
	}
	data.Dijelovi = map[string][]service.DioAkta{}
	for _, sec := range data.Dionice {
		data.Dijelovi[sec.Code] = s.DijeloviDionice(ctx, st, sec)
	}
	if zadnja, err := s.ZadnjeOcitanje(ctx, st.ID.String()); err == nil {
		data.Zadnje = zadnja
	}
	if izbor, err := s.IzborOcitanja(ctx, st, 200); err == nil { // bez njih obrazac kaže da se akt donosi po prognozi, kao i prije
		data.Izbor, data.IzborUcitan, data.Ocitanja = izbor, true, izbor.Ocitanja
	}
	data.ZaPrekid, _ = s.AktiZaPrekid(ctx, st.ID.String(), "") // bez njih prekid ide na zadnji ovjereni akt, kao i prije
	data.Tendencije = models.Tendencije
}

// letveZaAkt su letve po kojima bi priprema prihvatila akt (ista provjera).
// Izabrana letva je u popisu i kad nije među njima, da je izbor pokaže;
// nacrt po njoj priprema i dalje odbije s objašnjenjem.
func (h *AktiHandler) letveZaAkt(ctx context.Context, perms *models.UserPermissions, stupanj models.DefensePhase, izabrana *models.Station) []models.Station {
	sve, _ := h.stations.ListStations(ctx, "", "", "", false) // bez popisa ostaje izabrana letva, a bez nje izbor je prazan, kao i prije
	var out []models.Station
	ima := izabrana == nil
	for _, st := range sve {
		if len(st.SectionCodes) > 0 && h.akti().SmijeAktZaLetvu(ctx, perms, &st, stupanj) {
			out = append(out, st)
			ima = ima || st.ID == izabrana.ID
		}
	}
	if !ima {
		out = append([]models.Station{*izabrana}, out...)
	}
	return out
}

// ZadnjiVodostaj je očitanje za karticu letve: prvo s popisa za izbor, sa
// stanjem kvara uređaja, pa vrijednost uređaja pod ručnom oznakom kvara
// nije na kartici. Kad se popis nije dao pročitati, zadnje očitanje letve
// čiji vodostaj smije dići stadij. nil kad ga letva nema.
func (d AktiPageData) ZadnjiVodostaj() *service.OcitanjeZaAkt {
	switch {
	case len(d.Ocitanja) > 0:
		return &d.Ocitanja[0]
	case !d.IzborUcitan && d.Zadnje != nil && d.Zadnje.VodostajZaStadij():
		return &service.OcitanjeZaAkt{Reading: *d.Zadnje}
	}
	return nil
}

// BezVodostajaKartice je natpis kartice letve kad očitanja za karticu nema.
func (d AktiPageData) BezVodostajaKartice() string {
	if d.Izbor.BezZadanog.Slucaj == service.KvarOznacen {
		return "mjerni uređaj je u kvaru"
	}
	return "nema očitanja s vodostajem"
}

// ZadanoOcitanje je redni broj očitanja koje obrazac nudi odabrano
// (service.IzborAkta.Zadano); -1 kad takvog nema.
func (d AktiPageData) ZadanoOcitanje() int {
	if !d.IzborUcitan {
		return -1
	}
	return d.Izbor.Zadano
}

// PrazanIzbor javlja nudi li obrazac „— bez očitanja —”: kad zadanog nema
// zbog kvara mjernog uređaja, i kad je to izabrano prije pitanja.
func (d AktiPageData) PrazanIzbor() bool {
	return d.Izbor.BezZadanog.Slucaj != service.BezKvara || d.Unos.BezOcitanja
}

// PomocOcitanja je rečenica ispod izbora očitanja.
func (d AktiPageData) PomocOcitanja() string {
	k := d.Izbor.BezZadanog
	switch {
	case k.Slucaj == service.KvarNepotvrden:
		return "Zadnje očitanje nije potvrđeno: " + k.Razlog + ". Odaberi ga samo ako znaš da je točno, ili upiši vodostaj."
	case k.Slucaj == service.KvarOznacen && len(d.Ocitanja) > 0:
		return "Mjerni uređaj je u kvaru, a zadnje dobro očitanje nije od danas. Odaberi ga samo ako još vrijedi, ili upiši vodostaj."
	case k.Slucaj == service.KvarOznacen:
		return "Mjerni uređaj je u kvaru, a dobrog očitanja nema. Upiši vodostaj ili prognozu."
	case d.Unos.BezOcitanja && len(d.Ocitanja) > 0:
		return "Odabrano je bez očitanja. Možeš odabrati očitanje ili upisati vodostaj."
	case len(d.Ocitanja) > 0:
		return "Zadano je zadnje; odaberi ono u kojem je vodostaj dosegao razinu. Tendencija se računa prema očitanju prije njega."
	}
	return "Letva nema očitanja s vodostajem; akt se donosi po prognozi."
}

// PodrucjaLetve su branjena područja dionica letve, svako jednom, redom
// kojim dionice dolaze
func (d AktiPageData) PodrucjaLetve() []models.Area {
	var out []models.Area
	for _, sec := range d.Dionice {
		if !slices.ContainsFunc(out, func(a models.Area) bool { return a.ID == sec.AreaID }) {
			out = append(out, models.Area{ID: sec.AreaID, SectorID: sec.SectorID, Name: sec.AreaName})
		}
	}
	return out
}

// PodrucjeIzbora je branjeno područje letve u izboru na obrascu akta (crtež
// „Novi akt · letva za dva BP-a”): naziv, oznaka akta o uspostavi koji u
// njemu po letvi već vrijedi i je li izabrano
type PodrucjeIzbora struct {
	models.Area
	NaSnazi string
	Izabran bool
}

// PodrucjaIzbora su područja letve za izbor na obrascu. Izabrano je ono iz
// unosa, inače prvo bez akta na snazi, inače prvo (Odluke (9. 11. 2026.):
// akt je uvijek za jedno područje).
func (d AktiPageData) PodrucjaIzbora() []PodrucjeIzbora {
	var out []PodrucjeIzbora
	for _, p := range d.PodrucjaLetve() {
		x := PodrucjeIzbora{Area: p}
		if i := slices.IndexFunc(d.ZaPrekid, func(a models.Akt) bool { return a.AreaID == p.ID }); i >= 0 {
			x.NaSnazi = d.ZaPrekid[i].Oznaka()
		}
		out = append(out, x)
	}
	izabrano := slices.IndexFunc(out, func(x PodrucjeIzbora) bool { return x.ID == d.Unos.Podrucje })
	if izabrano < 0 {
		izabrano = max(0, slices.IndexFunc(out, func(x PodrucjeIzbora) bool { return x.NaSnazi == "" }))
	}
	if len(out) > 0 {
		out[izabrano].Izabran = true
	}
	return out
}

// IzabranoPodrucje je broj izabranog područja na obrascu; 0 bez letve
func (d AktiPageData) IzabranoPodrucje() int {
	for _, p := range d.PodrucjaIzbora() {
		if p.Izabran {
			return p.ID
		}
	}
	return 0
}

// PodrucjaNaSnazi je rečenica uz izbor područja: u kojem području po letvi
// već vrijedi akt o uspostavi, npr. „Za BP 34 već vrijedi B-7/2026.”
func (d AktiPageData) PodrucjaNaSnazi() string {
	var dijelovi []string
	for _, p := range d.PodrucjaIzbora() {
		if p.NaSnazi != "" {
			dijelovi = append(dijelovi, "Za "+models.Terms().Get("bp")+" "+strconv.Itoa(p.ID)+" već vrijedi "+p.NaSnazi+".")
		}
	}
	return strings.Join(dijelovi, " ")
}

// OvjeraStupnja je rečenica „Tko ovjerava” za jedan stupanj obrane
type OvjeraStupnja struct {
	Stupanj models.DefensePhase
	Tekst   string
}

// UpozoriNaOznaku: akt ima istu oznaku kao drugi akt i sukob nije riješen.
// Slati se smije, ali uz upozorenje u kartici Slanje (crtež 4c, Odluke
// (6. 11. 2026.)). Isti nacrt ovjeren na dva čvora ovdje se ne broji.
func (d AktiPageData) UpozoriNaOznaku() bool {
	return len(d.Sukob.Drugi) > 0 && !d.Sukob.Rijesen()
}

// JosNeVrijedi javlja je li ovjeren akt još prije trenutka u kojem stupa na
// snagu: dotad stanje dionica ostaje kakvo jest, a slati se smije (crtež 4d)
func (d AktiPageData) JosNeVrijedi() bool {
	a := d.Akt
	return a != nil && a.Ovjeren() && !a.Storniran() && a.Vrijedi.After(time.Now())
}

// OvjeravaAkt je rečenica „Tko ovjerava” za stupanj i sektor ovog akta, u
// kartici Ovjera na stranici nacrta
func (d AktiPageData) OvjeravaAkt() string {
	if d.Akt == nil {
		return ""
	}
	return service.TkoOvjerava(d.Akt.Stupanj, d.Akt.Sektor)
}

// TkoOvjerava su rečenice „Tko ovjerava” za svaki stupanj koji obrazac
// nudi, u sektoru akta (sektor prve dionice letve, kao i u pripremi akta).
// Obrazac pokazuje onu za izabrani stupanj.
func (d AktiPageData) TkoOvjerava() []OvjeraStupnja {
	sektor := ""
	if len(d.Dionice) > 0 {
		sektor = d.Dionice[0].SectorID
	}
	out := make([]OvjeraStupnja, 0, len(d.Stupnjevi))
	for _, s := range d.Stupnjevi {
		out = append(out, OvjeraStupnja{Stupanj: s, Tekst: service.TkoOvjerava(s, sektor)})
	}
	return out
}

// obrazacVrijedi upisuje u obrazac „Vrijedi od”: sada, ili vrijeme upisano
// prije, kad se obrazac vraća s pitanjem za potvrdu ili kad je osoba
// promijenila letvu
func obrazacVrijedi(q url.Values, data *AktiPageData) {
	data.LocalValue = time.Now().In(models.Zagreb).Format("2006-01-02T15:04")
	if _, err := vrijemeIzPolja(q.Get("vrijedi")); err == nil {
		data.LocalValue = minutaPolja(q.Get("vrijedi"))
		data.VrijediUpisan = true
	}
	data.TraziPotvrduVrijedi = q.Get("potvrdi") == "vrijedi"
}

// UnosObrasca je ono što je osoba upisala u obrazac novog akta. Prognoza i
// napomena nose se i kad osoba promijeni letvu. Kad se obrazac vraća s
// greškom ili s pitanjem za potvrdu „Vrijedi od”, zadrži se sav unos, pa
// ispravljen nacrt nastaje iz istog unosa (Odluke (8. 10. 2026.), pitanje 17);
// dionice, očitanje i akt za prekid pripadaju letvi, pa se uz drugu letvu
// slože iznova.
type UnosObrasca struct {
	Vracen       bool   // obrazac je vraćen, pa sve ostaje kako je upisano
	Otvoren      string // čime je obrazac otvoren (otvorenZa)
	Podrucje     int
	Dionice      []string // označene dionice; nil = sve, prazno = nijedna
	Dijelovi     []string // označeni dijelovi kao „B.16.1/2”; nil = zadani
	OcitanjeID   string
	BezOcitanja  bool   // izabrano je „— bez očitanja —”
	RucniCm      string // rukom upisan vodostaj i vrijeme (datetime-local)
	RucnaJed     string // jedinica rukom upisanog vodostaja
	RucnoKad     string
	Tendencija   string
	PrekidaAktID string
	Prognoza     string
	Napomena     string
	Led          bool // obrana od leda
}

// unosObrasca čita unos iz adrese: prognozu i napomenu uvijek, a ostalo
// samo iz povratka na obrazac (natragNaObrazac)
func unosObrasca(q url.Values) UnosObrasca {
	u := UnosObrasca{Prognoza: q.Get("prognoza"), Napomena: q.Get("napomena"), PrekidaAktID: q.Get("prekida_akt_id"), Led: q.Get("led") == "1", Otvoren: otvorenZa(q)}
	// područje i akt za prekid nosi i novi akt umjesto poništenog
	u.Podrucje, _ = strconv.Atoi(q.Get("podrucje")) // bez broja područje se bira iznova
	if q.Get("vraceno") != "1" {
		return u
	}
	u.Vracen = true
	u.Dionice, u.Dijelovi, u.OcitanjeID = append([]string{}, q["dionica"]...), append([]string{}, q["dio"]...), q.Get("ocitanje_id")
	u.BezOcitanja = u.OcitanjeID == "" && q.Get("bez_ocitanja") == "1"
	u.Tendencija, u.RucniCm, u.RucnoKad, u.RucnaJed = q.Get("tendencija"), q.Get("vodostaj_rucno"), q.Get("vodostaj_kad"), q.Get("vodostaj_jedinica")
	return u
}

// otvorenZa je dio adrese koji kaže za što je obrazac otvoren: letva, radnja,
// stupanj i akt koji se prekida ili zamjenjuje. Po njemu preglednik razlikuje
// upisano u dva obrasca iste letve, a „Odbaci upisano” ponovno otvori isti.
// Vraćen obrazac nosi ono čime je otvoren prvi put.
func otvorenZa(q url.Values) string {
	if q.Get("vraceno") == "1" && q.Get("otvoren") != "" {
		return q.Get("otvoren")
	}
	polja := []string{"station", "radnja", "stupanj", "podrucje", "prekida_akt_id", "led", "umjesto"}
	if q.Get("umjesto") != "" {
		polja = append(polja, "napomena") // rečenica o poništenom aktu, ne upis osobe
	}
	out := url.Values{}
	for _, k := range polja {
		if v := q.Get(k); v != "" {
			out.Set(k, v)
		}
	}
	return out.Encode()
}

// pocetneDionice označi u svježe otvorenom obrascu dionice poništenog akta
// umjesto kojeg se izdaje novi, odnosno one koje „Prekini” prekida. Vraćen
// obrazac ostaje kakav je poslan.
func pocetneDionice(ctx context.Context, s *service.AktService, umjesto string, data *AktiPageData) {
	if data.Unos.Vracen {
		return
	}
	if umjesto != "" {
		unosPonistenog(ctx, s, umjesto, data)
	}
	if data.Unos.PrekidaAktID != "" {
		oznaciDioniceZaPrekid(ctx, s, data)
	}
}

// unosPonistenog označi u obrascu iste dionice i iste njihove dijelove koje
// je obuhvaćao poništeni akt id. Kad se to ne može pročitati, ili dijelovi
// dionice u registru više nisu isti, ne označi ništa i kaže što treba
// označiti, da novi akt ne obuhvati drugo nego poništeni.
func unosPonistenog(ctx context.Context, s *service.AktService, id string, data *AktiPageData) {
	u := &data.Unos
	a, err := s.Get(ctx, id)
	if err != nil || a == nil || !a.Storniran() {
		u.Dionice, data.ErrorMessage = []string{}, "Poništeni akt nije pročitan, pa nijedna dionica nije označena. Označi dionice koje novi akt obuhvaća."
		return
	}
	u.Dionice, u.Dijelovi = a.Sifre(), []string{}
	var promijenjene []string
	for _, sec := range data.Dionice {
		oznaceni, isti := dijeloviPonistenog(ctx, s, *a, sec, data.Dijelovi[sec.Code])
		u.Dijelovi = append(u.Dijelovi, oznaceni...)
		if !isti {
			promijenjene = append(promijenjene, sec.Code)
		}
	}
	if len(promijenjene) > 0 {
		data.ErrorMessage = "Dijelovi u registru više nisu isti kao na poništenom aktu, pa nisu označeni. Označi ih za: " + strings.Join(promijenjene, ", ") + "."
	}
}

// dijeloviPonistenog su označeni dijelovi dionice za obrazac: oni iz
// poništenog akta, a za dionicu koje u njemu nema zadani. isti je false kad se
// dijelovi iz akta u registru više ne prepoznaju.
func dijeloviPonistenog(ctx context.Context, s *service.AktService, a models.Akt, sec models.Section, ponudeni []service.DioAkta) (out []string, isti bool) {
	naAktu := func(d service.DioAkta) bool { return d.Zadan }
	i := slices.IndexFunc(a.Dionice, func(d models.AktDionica) bool { return d.Code == sec.Code })
	if i >= 0 && len(ponudeni) > 1 {
		izAkta, isti := s.DijeloviAkta(ctx, sec, a.Dionice[i].Opis)
		if !isti {
			return nil, false
		}
		naAktu = func(d service.DioAkta) bool { return slices.Contains(izAkta, d.Seq) }
	}
	for _, d := range ponudeni {
		if naAktu(d) {
			out = append(out, sec.Code+"/"+strconv.Itoa(d.Seq))
		}
	}
	return out, true
}

// oznaciDioniceZaPrekid: obrazac otvoren s „Prekini” označi samo dionice na
// kojima odabrani akt još traje, a dionice poništenog prekida ostaju. Kad akt
// više ne traje, ne označi ništa i kaže zašto, da se ne prekine drugi akt.
func oznaciDioniceZaPrekid(ctx context.Context, s *service.AktService, data *AktiPageData) {
	dionice, err := s.DioniceZaPrekid(ctx, data.Unos.PrekidaAktID)
	if err != nil {
		data.Unos.Dionice = []string{}
		data.ErrorMessage = velikoSlovo(err.Error()) + ", pa nijedna dionica nije označena. Ako prekidaš drugi akt, označi njegove dionice."
		return
	}
	if data.Unos.Dionice == nil {
		data.Unos.Dionice = dionice
	}
}

// ImaDionicu javlja je li dionica označena
func (u UnosObrasca) ImaDionicu(kod string) bool {
	return u.Dionice == nil || slices.Contains(u.Dionice, kod)
}

// ImaDio javlja je li dio dionice označen
func (u UnosObrasca) ImaDio(kod string, d service.DioAkta) bool {
	if u.Dijelovi == nil {
		return d.Zadan
	}
	return slices.Contains(u.Dijelovi, kod+"/"+strconv.Itoa(d.Seq))
}

// ImaVisestrukih javlja nudi li obrazac kvačice dijelova: dionica letve ima
// više od jednog dijela
func (d AktiPageData) ImaVisestrukih() bool {
	for _, x := range d.Dijelovi {
		if len(x) > 1 {
			return true
		}
	}
	return false
}

// dijeloviIzObrasca su označeni dijelovi po dionici. Kad obrazac kvačice
// dijelova nije nudio, nil: tada se uzimaju zadani dijelovi.
func dijeloviIzObrasca(f url.Values) map[string][]int {
	if f.Get("dijelovi") != "1" {
		return nil
	}
	out := map[string][]int{}
	for _, v := range f["dio"] {
		i := strings.LastIndex(v, "/")
		if i <= 0 {
			continue
		}
		if n, err := strconv.Atoi(v[i+1:]); err == nil {
			out[v[:i]] = append(out[v[:i]], n)
		}
	}
	return out
}

// Ocitanje javlja je li očitanje id odabrano (prazan id je „— bez očitanja
// —”); bez zadržanog izbora odabrano je zadano
func (u UnosObrasca) Ocitanje(id string, zadano bool) bool {
	switch {
	case u.OcitanjeID != "":
		return u.OcitanjeID == id
	case u.BezOcitanja:
		return id == ""
	}
	return zadano
}

// rucnoOcitanje čita rukom upisan vodostaj i vrijeme iz obrasca; prazan
// vodostaj znači da se akt poziva na očitanje s automatike. Na letvi st koja
// smije primiti kotu vodostaj je u odabranoj jedinici.
func rucnoOcitanje(z *service.ZahtjevAkta, st *models.Station, f url.Values) error {
	cm := strings.TrimSpace(f.Get("vodostaj_rucno"))
	if cm == "" {
		return nil
	}
	rd, err := rucnoNaLetvi(st, cm, f.Get("vodostaj_jedinica"))
	if err != nil {
		return err
	}
	z.RucniCm, z.RucnaKota, z.RucnaJedinica = rd.LevelCm, rd.KotaCm, rd.Jedinica
	if t, err := vrijemeIzPolja(f.Get("vodostaj_kad")); err == nil {
		z.RucnoKad = t
	}
	return nil
}

// rucnoNaLetvi je rukom upisan vodostaj na letvi st: vodostaj u cm, a uz njega
// jedinica i upisana kota kad letva kotu smije primiti
func rucnoNaLetvi(st *models.Station, upisano, jedinica string) (rd models.Reading, err error) {
	var v int
	if st == nil || !st.UpisujeKotu() {
		if v, err = strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(upisano, "cm"))); err != nil {
			return rd, fmt.Errorf("vodostaj „%s” nije cijeli broj centimetara", upisano)
		}
		return models.Reading{LevelCm: &v}, nil
	}
	if v, jedinica, err = vodostajIzUnosa(*st, upisano, jedinica, nil); err != nil {
		return rd, err
	}
	rd = models.Reading{LevelCm: &v, Jedinica: jedinica}
	rd.NaPovrsinu(*st)
	return rd, nil
}

// letvaAkta je letva akta, da se zna u kojoj se jedinici upisuje vodostaj; nil
// kad je nema ili se ne da pročitati (to javi servis)
func (h *AktiHandler) letvaAkta(ctx context.Context, id string) *models.Station {
	if h.ocitanja == nil {
		return nil
	}
	return h.ocitanja.LetveOcitanja(ctx, &models.Reading{StationID: id})[0]
}

// rucniVodostajAkta je polje za rukom upisan vodostaj na letvi koja smije
// primiti kotu; prazno za ostale. unos i jedinica su ono što je već upisano.
func (h *AktiHandler) rucniVodostajAkta(ctx context.Context, st *models.Station, unos, jedinica string) PoljeVodostaja {
	if st == nil || !st.UpisujeKotu() || h.ocitanja == nil {
		return PoljeVodostaja{}
	}
	p := poljeVodostaja("vodostaj_jedinica", st, nil, jedinica, h.ocitanja.ZadnjaJedinica(ctx, st.ID.String()))
	p.Polje, p.Natpis, p.Vrijednost = "vodostaj_rucno", "Upiši vodostaj", unos
	return p
}

// natragNaObrazac je povratak na obrazac nakon odbijenog nacrta: obrazac
// zadrži sve upisano (unosObrasca), a kad nacrt traži potvrdu „Vrijedi od”,
// ponudi i nju
func natragNaObrazac(r *http.Request, err error) string {
	q := url.Values{"vraceno": {"1"}, "station": {r.FormValue("station_id")}, "vrijedi": {r.FormValue("vrijedi")}, "dionica": r.Form["dionica"], "dio": r.Form["dio"]}
	var p *service.TrebaPotvrduError
	if errors.As(err, &p) {
		q.Set("potvrdi", "vrijedi")
	}
	for _, k := range []string{"radnja", "stupanj", "podrucje", "ocitanje_id", "bez_ocitanja", "vodostaj_rucno", "vodostaj_jedinica", "vodostaj_kad", "tendencija", "prekida_akt_id", "prognoza", "napomena", "led", "otvoren"} {
		q.Set(k, r.FormValue(k))
	}
	return natragUzOznaku(r, "/akti/novi?"+q.Encode(), err)
}

// NoviUmjestoPonistenog je adresa obrasca za akt koji ispravlja poništen akt:
// ista letva, radnja, stupanj, područje, dionice s dijelovima (unosPonistenog)
// i akt za prekid, a u napomeni piše koji akt zamjenjuje (Odluke (9. 11. 2026.))
func (d AktiPageData) NoviUmjestoPonistenog() string {
	a := d.Akt
	if a == nil || !a.Storniran() {
		return ""
	}
	q := url.Values{"station": {a.StationID}, "radnja": {a.Radnja}, "stupanj": {string(a.Stupanj)},
		"podrucje": {strconv.Itoa(a.AreaID)}, "napomena": {models.RecenicaZamjene(*a)}, "umjesto": {a.ID}}
	if a.PrekidaAktID != "" {
		q.Set("prekida_akt_id", a.PrekidaAktID)
	}
	if a.Led {
		q.Set("led", "1")
	}
	return "/akti/novi?" + q.Encode()
}

// ObranaSektora je način rada sektora za stranice akata: otvoren dnevnik
// COP-a znači aktivnu obranu, bez njega je preventivna; Greska znači da se
// dnevnici nisu dali pročitati
type ObranaSektora struct {
	Sektor        string
	Centar        string
	Dnevnik       *models.Journal
	Greska        bool
	OtvaraDnevnik bool
	VidiDnevnik   bool
}

// Aktivna javlja je li obrana u sektoru aktivna
func (o ObranaSektora) Aktivna() bool { return o.Dnevnik != nil }

func vidiDnevnikCOP(perms *models.UserPermissions) bool {
	return perms.IsGlobalAdmin || !service.JeIzvodjacZaCOP(&perms.User)
}

// sektorPodrucja javlja ima li osoba zaduženje na nekom području sektora
func sektorPodrucja(perms *models.UserPermissions, sektor string) bool {
	for _, d := range perms.User.Duties {
		if d.IsActive && d.SectorID != nil && *d.SectorID == sektor {
			return true
		}
	}
	return false
}

func (h *AktiHandler) dioniceLetve(ctx context.Context, st *models.Station) []models.Section {
	s := h.akti()
	if s == nil {
		return nil
	}
	return s.DioniceLetve(ctx, st)
}

// HandleCreate sastavlja nacrt iz obrasca i sprema ga
func (h *AktiHandler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.svc(w)
	if s == nil {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/akti/novi", "error", "Neispravan zahtjev")
		return
	}
	z, err := zahtjevIzObrasca(r, h.letvaAkta(r.Context(), r.FormValue("station_id")))
	var a *models.Akt
	var vec bool
	if err == nil {
		a, vec, err = s.SastaviNacrtJednom(r.Context(), perms, u, z, oznakaIzObrasca(r))
	}
	if err != nil {
		redirectWith(w, r, natragNaObrazac(r, err), "error", err.Error())
		return
	}
	redirectWith(w, r, "/akti/"+a.ID, "success", h.porukaNovogAkta(r.Context(), perms, u, z, a, vec))
}

// zahtjevIzObrasca čita zahtjev za nacrt iz poslanog obrasca za letvu st
func zahtjevIzObrasca(r *http.Request, st *models.Station) (service.ZahtjevAkta, error) {
	z := service.ZahtjevAkta{
		StationID: r.FormValue("station_id"), Radnja: r.FormValue("radnja"), Stupanj: models.DefensePhase(r.FormValue("stupanj")),
		Prognoza: r.FormValue("prognoza"), Napomena: r.FormValue("napomena"), Dionice: r.Form["dionica"], Dijelovi: dijeloviIzObrasca(r.Form),
		OcitanjeID: r.FormValue("ocitanje_id"), BezOcitanja: r.FormValue("bez_ocitanja") == "1", Tendencija: r.FormValue("tendencija"),
		PrekidaAktID: r.FormValue("prekida_akt_id"), PotvrdaVrijedi: r.FormValue("potvrda_vrijedi") == "1", Led: r.FormValue("led") == "1",
	}
	z.Podrucje, _ = strconv.Atoi(r.FormValue("podrucje")) // bez broja servis traži izbor kad letva ima više područja
	if t, err := vrijemeIzPolja(r.FormValue("vrijedi")); err == nil {
		z.Vrijedi = t
	}
	if err := oznaceneDionice(r.Form); err != nil {
		return z, err
	}
	return z, rucnoOcitanje(&z, st, r.Form)
}

// oznaceneDionice: obrazac koji je ponudio dionice mora imati barem jednu
// označenu; bez izbora bi akt inače obuhvatio sve dionice letve
func oznaceneDionice(f url.Values) error {
	if f.Get("dionice") == "1" && len(f["dionica"]) == 0 {
		return errors.New("nacrt nije sastavljen jer nijedna dionica nije označena; označi barem jednu dionicu")
	}
	return nil
}

// porukaNovogAkta je poruka nakon sastavljanja nacrta; pri ponovnom slanju ne
// upisuje ponovno ručno očitanje i javlja je li akt u međuvremenu već ovjeren
func (h *AktiHandler) porukaNovogAkta(ctx context.Context, perms *models.UserPermissions, u *models.User, z service.ZahtjevAkta, a *models.Akt, vec bool) string {
	if !vec {
		return "Nacrt je sastavljen. " + h.upisiRucnoOcitanje(ctx, perms, u, z) + "Pregledaj ga i ovjeri."
	}
	if a.Ovjeren() {
		return "Akt " + a.Oznaka() + " iz ovog obrasca već je sastavljen i ovjeren."
	}
	return "Nacrt je već sastavljen. Pregledaj ga i ovjeri."
}

// upisiRucnoOcitanje upisuje rukom upisan vodostaj akta i kao očitanje
// letve, istim putem i pravima kao ručni upis u Očitanjima; vraća rečenicu
// za poruku nakon nacrta (prazno kad vodostaj nije upisan rukom)
func (h *AktiHandler) upisiRucnoOcitanje(ctx context.Context, perms *models.UserPermissions, u *models.User, z service.ZahtjevAkta) string {
	if z.RucniCm == nil || h.ocitanja == nil {
		return ""
	}
	cm := *z.RucniCm
	rd := &models.Reading{StationID: z.StationID, MeasuredAt: z.RucnoKad.UTC(), LevelCm: &cm, KotaCm: z.RucnaKota, Jedinica: z.RucnaJedinica, Source: models.ReadingSourceManual,
		Observer: u.FullName, Note: "upisano uz nacrt akta"}
	if err := h.ocitanja.Create(ctx, perms, rd); err != nil {
		return "Vodostaj nije upisan u Očitanja: " + err.Error() + ". "
	}
	return "Vodostaj " + models.VodostajIliKota(cm) + " upisan je i u Očitanja letve. "
}

func (h *AktiHandler) ucitaj(w http.ResponseWriter, r *http.Request) (*service.AktService, *models.Akt) {
	s := h.svc(w)
	if s == nil {
		return nil, nil
	}
	a, err := s.Get(r.Context(), r.PathValue("id"))
	// nacrt drugog sektora otvara se kao da ga nema, kao i na popisu
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if err != nil || !service.VidiAkt(perms, a) {
		http.NotFound(w, r)
		return nil, nil
	}
	return s, a
}

// ovjeraIPonistenje javlja nudi li stranica akta ovjeru (nacrta) i
// poništenje (ovjerenog akta). Tuđim očima ne nudi ni jedno: oboje se
// potpisuje na ime osobe.
func ovjeraIPonistenje(r *http.Request, s *service.AktService, perms *models.UserPermissions, u *models.User, a *models.Akt) (ovjeri, ponisti bool) {
	if viewing, _ := r.Context().Value(contextKeyViewing).(bool); viewing {
		return false, false
	}
	return !a.Ovjeren() && s.SmijeOvjeriti(perms, a), s.SmijePonistiti(perms, u, a)
}

// prekidljivi su akti uz koje stranica nudi „Prekini” (AktService.Prekidljivi);
// tuđim očima ne nudi ništa, jer nacrt nastaje na ime osobe
func prekidljivi(r *http.Request, s *service.AktService, perms *models.UserPermissions, akti []models.Akt) map[string]bool {
	if viewing, _ := r.Context().Value(contextKeyViewing).(bool); viewing {
		return nil
	}
	return s.Prekidljivi(r.Context(), perms, akti)
}

// ShowAkt prikazuje akt: tekst kako će stajati na papiru, primatelje i ovjeru
// nijeUzet su razlozi zbog kojih ovjeren akt nije uzet u stanje obrane; kad
// se akti sektora ne daju pročitati, traka se ne pokazuje
func nijeUzet(ctx context.Context, s *service.AktService, a *models.Akt) []models.GreskaSlijeda {
	razlozi, err := s.ZastoNijeUzet(ctx, a)
	if err != nil {
		log.Printf("akt %s: stanje obrane: %v", a.ID, err)
	}
	return razlozi
}

func (h *AktiHandler) ShowAkt(w http.ResponseWriter, r *http.Request) {
	u, perms, data := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	data.Akt = a
	data.Nedovrseno = s.Nedovrseno(a.ID)
	data.NijeUzet = nijeUzet(r.Context(), s, a)
	data.Potpis = service.ProvjeriPotpis(a)
	data.SmijePripremiti = !a.Ovjeren() && s.SmijePripremiti(perms, u, a)
	data.Slanje = h.slanjeZaStranicu(r, s, perms, u, a)
	data.IzvornikNijeOvdje = izvornikAktaNijeOvdje(r.Context(), s, a)
	data.SmijeOvjeriti, data.SmijePonistiti = ovjeraIPonistenje(r, s, perms, u, a)
	data.SmijeZamijenitiSken = data.SmijePonistiti && s.SmijeZamijenitiSken(r.Context(), perms, u, a)
	data.SmijePrekinuti = prekidljivi(r, s, perms, []models.Akt{*a})[a.ID]
	if data.SmijeOvjeriti {
		// sken ovjere učitava samo onaj tko akt smije ovjeriti
		data.MoguPotpisati = s.MoguPotpisati(a)
	}
	data.SmijeObrisati = !a.Ovjeren() && u != nil && (a.IzradioID == u.ID.String() || s.SmijeOvjeriti(perms, a))
	data.SmijeUreditiNacrt = !a.Ovjeren() && service.SmijeUreditiNacrt(perms, u, a)
	data.SmijeObrisatiTrajno = s.SmijeObrisatiTrajno(r.Context(), perms, a)
	odbijenoPonistenje(r, s, perms, &data)
	h.sukobAkta(r.Context(), s, perms, a, &data)
	pregledPrimatelja(r.Context(), s, a, &data)
	h.kvarNacrta(r.Context(), s, a, &data)
	for i := range data.Sektori {
		if data.Sektori[i].ID == a.Sektor {
			data.Sektor = &data.Sektori[i]
		}
	}
	if areas, err := h.users.ListAreas(a.Sektor); err == nil {
		for i := range areas {
			if areas[i].ID == a.AreaID {
				data.Podrucje = &areas[i]
			}
		}
	}
	data.Ovjeritelj = h.ovjeriteljAkta(a)
	if err := h.tmplAkt.ExecuteTemplate(w, "akt.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// odbijenoPonistenje upisuje u stranicu akta poruku odbijenog poništenja,
// upisani razlog i kasniji akt koji treba najprije poništiti, ako ga osoba
// smije vidjeti
func odbijenoPonistenje(r *http.Request, s *service.AktService, perms *models.UserPermissions, data *AktiPageData) {
	q := r.URL.Query()
	data.StornoOdbijen, data.RazlogStorna = q.Get("storno"), q.Get("razlog")
	if id := q.Get("kasniji"); id != "" && data.StornoOdbijen != "" {
		if k, err := s.Get(r.Context(), id); err == nil && service.VidiAkt(perms, k) {
			data.KasnijiAkt = k
		}
	}
}

// sukobAkta upisuje u stranicu akta sukob njegove oznake i smije li ga
// osoba označiti riješenim
func (h *AktiHandler) sukobAkta(ctx context.Context, s *service.AktService, perms *models.UserPermissions, a *models.Akt, data *AktiPageData) {
	h.sukobiOznaka(ctx, s, data)
	data.Sukob = data.Sukobi[a.ID]
	data.SmijeRijesitiOznaku = data.Sukob.Ima() && service.SmijeRijesitiOznaku(perms, a)
	data.PotpisiOvjera = potpisiOvjera(data.Sukob.Ovjere)
}

// potpisiOvjera su stanja elektroničkog potpisa ovjera, po kodu ovjere
func potpisiOvjera(ovjere []models.Akt) map[string]string {
	out := map[string]string{}
	for i := range ovjere {
		out[ovjere[i].OvjeraKod] = service.ProvjeriPotpis(&ovjere[i])
	}
	return out
}

// pregledPrimatelja upisuje u stranicu nacrta ono što ovjera traži da se
// pogleda: popis primatelja složen iznova (razliku prema nacrtu, upozorenja
// i otisak popisa) i pitanje uz „Vrijedi od”
func pregledPrimatelja(ctx context.Context, s *service.AktService, a *models.Akt, data *AktiPageData) {
	if a.Ovjeren() || !(data.SmijeOvjeriti || data.SmijePripremiti) {
		return
	}
	p := s.PregledPrimatelja(ctx, a)
	data.Pregled = &p
	if data.SmijeOvjeriti {
		data.PopisSaPapira, data.OtisakPopisa = popisSaPapira(a.Primatelji), service.OtisakPopisaNacrta(a)
	}
	data.PitanjeVrijedi = service.PitanjeVrijediZaOvjeru(*a, time.Now())
}

// PrimateljSaPapira je redak popisa „O tome obavijest” kako stoji na ispisu
type PrimateljSaPapira struct {
	Broj         string // „3.”, a kod podstavke „–”
	Naziv, Email string
}

// popisSaPapira je popis primatelja s brojevima kao na ispisu nacrta, da se
// može usporediti s potpisanim papirom
func popisSaPapira(primatelji []models.AktPrimatelj) []PrimateljSaPapira {
	brojevi := models.RedniBrojevi(primatelji)
	out := make([]PrimateljSaPapira, 0, len(primatelji))
	for i, p := range primatelji {
		r := PrimateljSaPapira{Broj: fmt.Sprintf("%d.", brojevi[i]), Naziv: p.Naziv, Email: p.Email}
		if p.Podstavka() {
			r.Broj, r.Naziv = "–", p.NazivBezCrtice()
		}
		out = append(out, r)
	}
	return out
}

// potvrdaOvjere su potvrde iz obrasca ovjere: otisak popisa primatelja koji
// je osoba vidjela, kvačica uz upozorenje o popisu, kvačica uz „Vrijedi
// od” izvan uobičajenog raspona i kvačica uz vodostaj uređaja u kvaru
func potvrdaOvjere(r *http.Request) service.PotvrdaOvjere {
	return service.PotvrdaOvjere{
		Otisak:       r.FormValue("otisak"),
		OtisakNacrta: r.FormValue("otisak_nacrta"),
		OtisakPopisa: r.FormValue("otisak_popisa"),
		Primatelji:   r.FormValue("potvrda_primatelja") == "1",
		Vrijedi:      r.FormValue("potvrda_vrijedi") == "1",
		Kvar:         r.FormValue("potvrda_kvar") == "1",
	}
}

const errZastarjelaStranicaAkta = "stranica akta je zastarjela; osvježi je, pročitaj nacrt i ovjeri ponovno"

// provjeriOtisakZahtjeva odbija ovjeru sa stranice otvorene prije nego što je
// program počeo provjeravati je li se nacrt promijenio.
func provjeriOtisakZahtjeva(p service.PotvrdaOvjere, a *models.Akt) error {
	if p.OtisakNacrta == "" && !a.Ovjeren() {
		return errors.New(errZastarjelaStranicaAkta)
	}
	return nil
}

// ovjeriSaStranice ovjerava nacrt u goCOP-u sa stranice akta, koja pokazuje
// popis primatelja složen iznova: bez otiska tog popisa (osoba ga nije
// vidjela) ni bez otiska nacrta ovjera se ne izvodi
func ovjeriSaStranice(r *http.Request, s *service.AktService, perms *models.UserPermissions, u *models.User, a *models.Akt) (*models.Akt, []string, error) {
	p := potvrdaOvjere(r)
	if p.Otisak == "" && !a.Ovjeren() {
		return nil, nil, errors.New("prije ovjere otvori stranicu akta i pregledaj popis primatelja koji se slaže pri ovjeri")
	}
	if err := provjeriOtisakZahtjeva(p, a); err != nil {
		return nil, nil, err
	}
	return s.Ovjeri(r.Context(), perms, u, a.ID, p)
}

// HandleSloziPrimatelje slaže popis primatelja nacrta iznova
func (h *AktiHandler) HandleSloziPrimatelje(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	novi, err := s.PonovnoSloziPrimatelje(r.Context(), perms, u, a.ID)
	if err != nil {
		redirectWith(w, r, "/akti/"+a.ID, "error", err.Error())
		return
	}
	poruka := "Popis primatelja ponovno je složen."
	if len(novi.UpozorenjaPrimatelja) > 0 {
		poruka += " Upozorenje uz popis i dalje stoji; pogledaj ga prije ovjere."
	}
	redirectWith(w, r, "/akti/"+a.ID+"#primatelji", "success", poruka)
}

// HandleRijesiOznaku označava sukob oznake akta riješenim, s napomenom
func (h *AktiHandler) HandleRijesiOznaku(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	if err := s.RijesiOznaku(r.Context(), perms, u, a.ID, r.FormValue("napomena")); err != nil {
		redirectWith(w, r, "/akti/"+a.ID, "error", err.Error())
		return
	}
	redirectWith(w, r, "/akti/"+a.ID, "success", "Sukob oznake "+a.Oznaka()+" označen je riješenim; rješenje vide sva računala.")
}

// HandleTekst sprema ispravljeni tekst nacrta
func (h *AktiHandler) HandleTekst(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/akti/"+a.ID+"#uredi", "error", "Neispravan zahtjev")
		return
	}
	// greška vraća na panel ispravka teksta, a uspjeh na stranicu akta
	if _, err := s.UrediTekst(r.Context(), perms, u, a.ID, r.FormValue("uvod"), r.FormValue("izvan_snage"), r.FormValue("zavrsno"), r.FormValue("napomena")); err != nil {
		redirectWith(w, r, "/akti/"+a.ID+"#uredi", "error", err.Error())
		return
	}
	redirectWith(w, r, "/akti/"+a.ID, "success", "Tekst nacrta je spremljen.")
}

// ShowSpranca prikazuje šprancu sektora za uređivanje
func (h *AktiHandler) ShowSpranca(w http.ResponseWriter, r *http.Request) {
	_, perms, data := h.base(r)
	s := h.svc(w)
	if s == nil {
		return
	}
	data.SektorID = r.URL.Query().Get("sektor")
	if data.SektorID == "" && perms != nil {
		if moji := perms.SektoriRada(); len(moji) > 0 {
			data.SektorID = moji[0]
		}
		if data.SektorID == "" && len(data.Sektori) > 0 {
			data.SektorID = data.Sektori[0].ID
		}
	}
	ucitajSprancuStranice(r.Context(), s, &data)
	data.Zadana = models.ZadanaSpranca(data.SektorID)
	data.SmijeUrediti = perms != nil && perms.CanAdminister(data.SektorID, 0)
	data.CipoviSektora = cipoviJednogSektora("/akti/spranca", data.Sektori, data.SektorID)
	if err := h.tmplSpranca.ExecuteTemplate(w, "spranca.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

const sprancaNijeProcitana = "Tekst akata sektora trenutačno se ne da pročitati. Otvori stranicu ponovno malo kasnije."

// ucitajSprancuStranice čita tekst akata sektora za stranicu špranče; kad se
// ne da pročitati, bilježi kvar i skriva obrazac za spremanje.
func ucitajSprancuStranice(ctx context.Context, s *service.AktService, data *AktiPageData) {
	sp, err := s.Spranca(ctx, data.SektorID)
	data.SprancaNijeProcitana = zabiljeziNeprocitano(&data.ErrorMessage, "špranca akata, sektor "+data.SektorID, sprancaNijeProcitana, err)
	if !data.SprancaNijeProcitana {
		data.Spranca = sp
	}
}

// HandleStorno poništava ovjeren akt (storno), uz razlog: akt ostaje u
// popisu, označen, a stanje i povijest obrane računaju se bez njega
func (h *AktiHandler) HandleStorno(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	razlog := r.FormValue("razlog")
	a, upozorenja, err := s.Storniraj(r.Context(), perms, u, a.ID, razlog)
	if err != nil {
		redirectWith(w, r, natragNaStorno(r.PathValue("id"), razlog, err), "storno", "Akt nije poništen: "+err.Error())
		return
	}
	redirectWith(w, r, "/akti/"+a.ID, "success", "Akt "+a.Oznaka()+" je poništen."+nijeSveDovrseno(upozorenja))
}

// natragNaStorno je adresa na koju se vraća odbijeno poništenje (crtež 4h):
// panel ostaje otvoren s upisanim razlogom, a kad je na putu kasniji akt,
// stranica nudi da se otvori on
func natragNaStorno(id, razlog string, err error) string {
	q := url.Values{}
	if razlog = strings.TrimSpace(razlog); razlog != "" {
		q.Set("razlog", razlog)
	}
	if k := (*service.KasnijiAktError)(nil); errors.As(err, &k) {
		q.Set("kasniji", k.Kasniji.ID)
	}
	natrag := "/akti/" + id
	if len(q) > 0 {
		natrag += "?" + q.Encode()
	}
	return natrag + "#ponisti"
}

// HandleSpranca sprema šprancu sektora; "zadano" vraća zadani tekst
func (h *AktiHandler) HandleSpranca(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s := h.svc(w)
	if s == nil {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/akti/spranca", "error", "Neispravan zahtjev")
		return
	}
	sektor := r.FormValue("sektor")
	natrag := "/akti/spranca?sektor=" + sektor
	sp := sprancaIzObrasca(r, sektor)
	if err := s.SpremiSprancu(r.Context(), perms, u, &sp); err != nil {
		redirectWith(w, r, natrag, "error", err.Error())
		return
	}
	redirectWith(w, r, natrag, "success", "Špranca je spremljena; vrijedi za nove nacrte.")
}

// sprancaIzObrasca je špranča iz obrasca; uz "zadano" zadani tekst. Prazno
// polje članka, pojave leda ili završne rečenice za led ostaje zadano.
// Primatelji uz obranu od leda nisu tekst propisa, pa ih „Vrati zadano” ne briše.
func sprancaIzObrasca(r *http.Request, sektor string) models.Spranca {
	sp := models.ZadanaSpranca(sektor)
	sp.PrimateljiLed = models.ProcitajPrimateljeLeda(r.FormValue("primatelji_led"))
	if r.FormValue("zadano") != "" {
		return sp
	}
	sp.Osnova, sp.Zavrsno, sp.Poveznice = r.FormValue("osnova"), r.FormValue("zavrsno"), strings.TrimSpace(r.FormValue("poveznice"))
	upisi := func(m map[models.DefensePhase]string, p models.DefensePhase, polje string) {
		if v := strings.TrimSpace(r.FormValue(polje)); v != "" {
			m[p] = v
		}
	}
	for _, p := range models.StupnjeviAkta {
		upisi(sp.Clanci, p, "clanak_"+string(p))
		if models.LedDopusten(p) {
			upisi(sp.OkidaciLeda, p, "okidac_leda_"+string(p))
		}
	}
	if z := strings.TrimSpace(r.FormValue("zavrsno_led")); z != "" {
		sp.ZavrsnoLed = z
	}
	return sp
}

// HandleOvjeri ovjerava nacrt
func (h *AktiHandler) HandleOvjeri(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	a, upozorenja, err := ovjeriSaStranice(r, s, perms, u, a)
	if err != nil {
		redirectWith(w, r, "/akti/"+r.PathValue("id"), "error", err.Error())
		return
	}
	// PDF s otiskom žiga i skeniranog potpisa postaje izvornik i dijeli se;
	// akt je već ovjeren, pa izvornik nastaje i kad veza s preglednikom pukne
	ctx, gotovo := service.NakonUpisa(r.Context())
	defer gotovo()
	if err := h.spremiIzvornikOvjere(ctx, s, a); err != nil {
		s.ZapamtiNedovrseno(a.ID, "ovjere", "PDF izvornika nije spremljen: "+err.Error())
		redirectWith(w, r, "/akti/"+a.ID, "error", "Akt "+a.Oznaka()+" je ovjeren, ali nije sve dovršeno; što nedostaje piše na stranici akta.")
		return
	}
	redirectWith(w, r, "/akti/"+a.ID, "success", "Akt "+a.Oznaka()+" je ovjeren."+nijeSveDovrseno(upozorenja))
}

// spremiIzvornikOvjere čita žig sektora i sken potpisa te sprema PDF
// izvornika ovjerenog akta; ako se otisak ne da pročitati, izvornik ne sprema
func (h *AktiHandler) spremiIzvornikOvjere(ctx context.Context, s *service.AktService, a *models.Akt) error {
	otisci, err := s.OtisciAkta(ctx, a)
	if err != nil {
		return err
	}
	return s.SpremiIzvornikPDF(ctx, a, PDFAktaSaZigom(a, models.Terms(), h.ustrojAkta(a), otisci))
}

// HandleObrisi briše nacrt ili trajno briše ovjeren akt kad je opcija uključena
func (h *AktiHandler) HandleObrisi(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	if a.Ovjeren() {
		h.obrisiOvjerenTrajno(w, r, s, perms, a)
		return
	}
	if err := s.Obrisi(r.Context(), perms, u, a.ID); err != nil {
		redirectWith(w, r, "/akti/"+a.ID, "error", err.Error())
		return
	}
	redirectWith(w, r, "/akti", "success", "Nacrt je obrisan.")
}

// obrisiOvjerenTrajno trajno briše ovjeren akt i preusmjerava s kratkom
// porukom o brisanju i eventualnom upozorenju za povijest obrane.
func (h *AktiHandler) obrisiOvjerenTrajno(w http.ResponseWriter, r *http.Request, s *service.AktService, perms *models.UserPermissions, a *models.Akt) {
	upozorenja, err := s.ObrisiAktTrajno(r.Context(), perms, a.ID)
	if err != nil {
		redirectWith(w, r, "/akti/"+a.ID, "error", err.Error())
		return
	}
	poruka := "Akt " + a.Oznaka() + " je trajno obrisan, s izvornikom i dnevnikom slanja."
	if len(upozorenja) > 0 {
		poruka += " Povijest obrane ili privremena imenovanja nisu usklađeni; razlog piše u dnevniku programa."
	}
	redirectWith(w, r, "/akti", "success", poruka)
}

// IzvoziPDF daje akt kao PDF
func (h *AktiHandler) IzvoziPDF(w http.ResponseWriter, r *http.Request) {
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	pdf, gotovo := izvornikAktaZaIspis(w, r, s, a)
	if gotovo {
		return
	}
	if pdf == nil {
		// bez izvornika akt se crta iznova, sa žigom, ali bez skena potpisa
		otisci, err := s.OtisciIspisa(r.Context(), a)
		if err != nil {
			http.Error(w, "PDF akta nije otvoren: "+err.Error(), http.StatusInternalServerError)
			return
		}
		pdf = PDFAktaSaZigom(a, models.Terms(), h.ustrojAkta(a), otisci)
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+imeDatotekeAkta(a)+`"`)
	_, _ = w.Write(pdf)
}

// porukaPDFAktaNijeOvdje: izvornik akta postoji, a PDF još nije stigao na
// ovo računalo. Akt je u zajedničkom kanalu, pa ga svako računalo dohvaća
// i ne otpušta; zato poruka smije reći da će stići. Ne upućuje na računalo
// na kojem je akt ovjeren: nakon zamjene skena izvornik ima računalo na
// kojem je sken zamijenjen.
const porukaPDFAktaNijeOvdje = "PDF akta nije otvoren: izvornik akta, PDF kakav je ovjeren, još nije stigao na ovo računalo. " +
	"Stići će kad se ovo računalo razmijeni s računalom koje ga ima, a dotad ga otvori na tom računalu."

// izvornikAktaZaIspis daje PDF izvornika ovjerenog akta (PDF spremljen pri
// ovjeri ili sken s potpisom i žigom), bajt za bajt isti na svakom
// računalu; nil kad ga nema, pa se akt crta iznova (nacrt, akt bez
// izvornika). Kad izvornik postoji, a nije ovdje, ili se ne da pročitati,
// sam odgovori i javi gotovo: crtež pod imenom izvornika nije izvornik.
func izvornikAktaZaIspis(w http.ResponseWriter, r *http.Request, s *service.AktService, a *models.Akt) (pdf []byte, gotovo bool) {
	if !a.Ovjeren() {
		return nil, false
	}
	pdf, err := s.Izvornik(r.Context(), a.ID)
	switch {
	case errors.Is(err, service.ErrIzvornikAktaNijeOvdje):
		redirectWith(w, r, "/akti/"+a.ID, "error", porukaPDFAktaNijeOvdje)
		return nil, true
	case err != nil:
		http.Error(w, "PDF akta nije otvoren: izvornik akta nije se dao pročitati.", http.StatusInternalServerError)
		return nil, true
	}
	return pdf, false
}

// izvornikAktaNijeOvdje javlja da ovjeren akt ima izvornik, a njegov PDF još
// nije stigao na ovo računalo: stranica tada ne nudi ni PDF ni slanje
func izvornikAktaNijeOvdje(ctx context.Context, s *service.AktService, a *models.Akt) bool {
	if !a.Ovjeren() {
		return false
	}
	_, err := s.Izvornik(ctx, a.ID)
	return errors.Is(err, service.ErrIzvornikAktaNijeOvdje)
}

// IzvoziZaIspis daje PDF nacrta za ispis, vlastoručni potpis i žig
func (h *AktiHandler) IzvoziZaIspis(w http.ResponseWriter, r *http.Request) {
	_, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	ime := strings.TrimSuffix(strings.TrimSuffix(imeDatotekeAkta(a), ".pdf"), "-nacrt")
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+ime+`-za-ispis.pdf"`)
	_, _ = w.Write(PDFAktaZaIspis(a, models.Terms(), h.ustrojAkta(a)))
}

// HandleZamijeniSken stavlja novi sken ovjerenog akta umjesto dosadašnjeg,
// uz razlog; stari ostaje u povijesti akta
func (h *AktiHandler) HandleZamijeniSken(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	natrag := "/akti/" + a.ID + "#zamjena-skena"
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		redirectWith(w, r, natrag, "error", "Odaberi novi sken akta")
		return
	}
	f, _, err := r.FormFile("sken")
	if err != nil {
		redirectWith(w, r, natrag, "error", "Odaberi novi sken akta")
		return
	}
	defer f.Close()
	podaci, err := procitajDatoteku(f, 32<<20)
	if err != nil {
		redirectWith(w, r, natrag, "error", "Sken nije čitljiv: "+err.Error())
		return
	}
	a, err = s.ZamijeniSken(r.Context(), perms, u, a.ID, podaci, r.FormValue("razlog"))
	if err != nil {
		redirectWith(w, r, natrag, "error", "Sken nije zamijenjen: "+err.Error())
		return
	}
	redirectWith(w, r, "/akti/"+a.ID, "success", "Sken akta "+a.Oznaka()+" je zamijenjen. Stari sken ostaje u povijesti akta.")
}

// IzvoziZamijenjeniSken daje sken koji je na aktu zamijenjen novim
func (h *AktiHandler) IzvoziZamijenjeniSken(w http.ResponseWriter, r *http.Request) {
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	pdf := s.ZamijenjeniSken(r.Context(), a, r.PathValue("sazetak"))
	if pdf == nil {
		http.Error(w, "Ovog skena na ovom računalu nema. Ako je zamijenjen na drugom računalu, stići će razmjenom.", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="`+strings.TrimSuffix(imeDatotekeAkta(a), ".pdf")+`-zamijenjeni-sken.pdf"`)
	_, _ = w.Write(pdf) // klijent je mogao otići; nema kome javiti
}

// HandleUcitajSken prima sken ispisa potpisanog vlastoručno i ovjerenog žigom
func (h *AktiHandler) HandleUcitajSken(w http.ResponseWriter, r *http.Request) {
	u, perms, _ := h.base(r)
	s, a := h.ucitaj(w, r)
	if a == nil {
		return
	}
	// greška vraća na panel ispisa i skena, a ovjera na stranicu akta
	natrag := "/akti/" + a.ID + "#ispis"
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		redirectWith(w, r, natrag, "error", "Sken nije učitan: datoteka nije stigla cijela. Pokušaj ponovno.")
		return
	}
	f, _, err := r.FormFile("sken")
	if err != nil {
		redirectWith(w, r, natrag, "error", "Sken nije učitan: nije odabrana datoteka. Odaberi PDF sa skenom potpisanog akta.")
		return
	}
	defer f.Close()
	podaci, err := procitajDatoteku(f, 32<<20)
	if err != nil {
		redirectWith(w, r, natrag, "error", "Sken nije čitljiv: "+err.Error())
		return
	}
	p := potvrdaOvjere(r)
	if err := provjeriOtisakZahtjeva(p, a); err != nil {
		redirectWith(w, r, natrag, "error", err.Error())
		return
	}
	a, upozorenja, err := s.UcitajSkenirani(r.Context(), perms, u, a.ID, podaci, r.FormValue("potpisnik_id"), p)
	if err != nil {
		redirectWith(w, r, natrag, "error", err.Error())
		return
	}
	redirectWith(w, r, "/akti/"+a.ID, "success", "Akt "+a.Oznaka()+" je ovjeren: sken s potpisom i žigom ("+a.Rucno.Potpisnik+") je izvornik."+nijeSveDovrseno(upozorenja))
}

// nijeSveDovrseno je dodatak poruci o ovjeri ili poništenju akta kad koraci
// nakon upisa (povijest obrane, dnevnici) nisu svi uspjeli; što nedostaje
// piše na stranici akta (AktService.Nedovrseno)
func nijeSveDovrseno(upozorenja []string) string {
	if len(upozorenja) == 0 {
		return ""
	}
	return " Nije sve dovršeno; što nedostaje piše na stranici akta."
}

// sektorIPodrucje su podaci sektora i branjenog područja za zaglavlje akta
func (h *AktiHandler) sektorIPodrucje(a *models.Akt) (*models.Sector, *models.Area) {
	var sek *models.Sector
	if sektori, err := h.users.ListSectors(); err == nil {
		for i := range sektori {
			if sektori[i].ID == a.Sektor {
				sek = &sektori[i]
			}
		}
	}
	var area *models.Area
	if areas, err := h.users.ListAreas(a.Sektor); err == nil {
		for i := range areas {
			if areas[i].ID == a.AreaID {
				area = &areas[i]
			}
		}
	}
	return sek, area
}

// ustrojAkta su sektor, područje i, za akt područja ovjeren u zamjeni,
// onaj tko ga je ovjerio, s dužnostima: po njemu se bira zaglavlje
func (h *AktiHandler) ustrojAkta(a *models.Akt) UstrojAkta {
	var u UstrojAkta
	u.Sektor, u.Podrucje = h.sektorIPodrucje(a)
	u.Ovjeritelj = h.ovjeriteljAkta(a)
	return u
}

// ovjeriteljAkta je onaj tko je akt područja ovjerio u zamjeni; inače nil
func (h *AktiHandler) ovjeriteljAkta(a *models.Akt) *models.User {
	if !a.Ovjeren() || !a.UZamjeni || !a.PotpisujePodrucje() {
		return nil
	}
	if id, err := uuid.Parse(a.OvjerioID); err == nil {
		// bez računa ovjeritelja na ovom čvoru zaglavlje ostaje sektorsko
		if o, err := h.users.GetUserByID(id); err == nil {
			return o
		}
	}
	return nil
}

// imeDatotekeAkta je naziv PDF-a po uzoru na dosadašnje: vodomjer, radnja,
// stupanj, datum
func imeDatotekeAkta(a *models.Akt) string {
	stupanj := map[models.DefensePhase]string{models.PhasePrep: "PS", models.PhaseRegular: "RO", models.PhaseEmergency: "IO", models.PhaseState: "IS"}[a.Stupanj]
	radnja := "uspostava"
	if a.Radnja == models.AktPrekid {
		radnja = "prekid"
	}
	ime := a.StationName + "_" + radnja + "_" + stupanj + "_" + a.Vrijedi.In(models.Zagreb).Format("2006_01_02")
	if !a.Ovjeren() {
		ime += "_nacrt"
	}
	return sigurnoIme(ime) + ".pdf"
}

// ---- registar primatelja ----

// ShowPrimatelji prikazuje registar primatelja sektora
func (h *AktiHandler) ShowPrimatelji(w http.ResponseWriter, r *http.Request) {
	_, perms, data := h.base(r)
	s := h.svc(w)
	if s == nil {
		return
	}
	data.SektorID = r.URL.Query().Get("sektor")
	if data.SektorID == "" && perms != nil {
		if moji := perms.SektoriRada(); len(moji) > 0 {
			data.SektorID = moji[0]
		}
		if data.SektorID == "" && len(data.Sektori) > 0 {
			data.SektorID = data.Sektori[0].ID
		}
	}
	data.Podrucja, _ = h.users.ListAreas(data.SektorID)
	data.Primatelji, _ = s.Primatelji(r.Context(), data.SektorID)
	data.SmijeUrediti = perms != nil && perms.CanAdminister(data.SektorID, 0)
	data.CipoviSektora = cipoviJednogSektora("/akti/primatelji", data.Sektori, data.SektorID)
	if err := h.tmplPrimatelji.ExecuteTemplate(w, "primatelji.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HandleSavePrimatelj dodaje ili mijenja primatelja
func (h *AktiHandler) HandleSavePrimatelj(w http.ResponseWriter, r *http.Request) {
	_, perms, _ := h.base(r)
	s := h.svc(w)
	if s == nil {
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/akti/primatelji", "error", "Neispravan zahtjev")
		return
	}
	p := models.Primatelj{ID: r.FormValue("id"), Sektor: r.FormValue("sektor"), Naziv: r.FormValue("naziv"), Email: strings.TrimSpace(r.FormValue("email")),
		Skupina: r.FormValue("skupina"), OdStupnja: models.DefensePhase(r.FormValue("od_stupnja")), Aktivan: r.FormValue("aktivan") != "0"}
	p.AreaID, _ = strconv.Atoi(r.FormValue("area_id"))
	p.Redoslijed, _ = strconv.Atoi(r.FormValue("redoslijed"))
	natrag := "/akti/primatelji?sektor=" + p.Sektor
	if err := s.SpremiPrimatelja(r.Context(), perms, &p); err != nil {
		redirectWith(w, r, natrag, "error", err.Error())
		return
	}
	redirectWith(w, r, natrag, "success", "Primatelj je upisan.")
}

// HandleObrisiPrimatelja briše primatelja
func (h *AktiHandler) HandleObrisiPrimatelja(w http.ResponseWriter, r *http.Request) {
	_, perms, _ := h.base(r)
	s := h.svc(w)
	if s == nil {
		return
	}
	natrag := "/akti/primatelji?sektor=" + r.FormValue("sektor")
	if err := s.ObrisiPrimatelja(r.Context(), perms, r.PathValue("id")); err != nil {
		redirectWith(w, r, natrag, "error", err.Error())
		return
	}
	redirectWith(w, r, natrag, "success", "Primatelj je obrisan.")
}
