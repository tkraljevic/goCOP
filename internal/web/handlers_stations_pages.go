package web

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/arhiva"
	"gocop/internal/javnivodostaji"
	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/service"

	"github.com/google/uuid"
)

// Stranice registra postaja: jedna postaja i obrazac. Isti razlog kao kod
// vodotoka: puna stranica radi na telefonu i bez skripte.

// StationPageData je stranica jedne postaje ili njezina obrasca
type StationPageData struct {
	MapStationJSON       template.JS
	CurrentUser          *models.User
	Permissions          *models.UserPermissions
	Station              models.Station
	ZeroDatumHistoryJSON template.JS // promjene kote nule za obrazac, kao JS literal
	OgradeNizaJSON       template.JS // vlastite ograde uz nizove, za obrazac
	KrajnostiIzNizaJSON  template.JS // krajnosti iz podataka, za preuzimanje u obrazac
	ExtremesJSON         template.JS // zabilježeni ekstremi za obrazac
	ReturnLevelsJSON     template.JS // povratni vodostaji za obrazac
	Sections             []models.Section
	Episodes             []models.DefenseEpisode  // obrane vođene po ovoj letvi, najnovija prva
	Valovi               []models.Val             // valovi obrane izračunati iz niza, najnoviji prvi
	ValoviSvi            []models.Val             // svi valovi, prije rezanja na stranicu — izvješće bira po vrhu
	ValoviPager          Pager                    // listanje valova
	ValoviZbroj          []models.ZbrojStupnja    // koliko je koje stanje ukupno trajalo
	ValoviNiz            models.RazdobljeNiza     // na kojem je nizu računato
	ValoviPragovi        []models.PragObrane      // pragovi koji su ušli u izračun
	Nizovi               []models.HidroNiz        // što o ovoj letvi ima u arhivi
	Pregled              *models.HidroPregled     // karakteristične vrijednosti odabranog niza
	Profili              []models.ProfilKorita    // snimke poprečnog profila korita
	Profil               *models.ProfilKorita     // onaj koji se crta
	Krivulje             []models.HQKrivulja      // krivulje protoka po razdobljima
	JavnePostaje         []javnivodostaji.Postaja // javni popis postaja za povezivanje; prazno bez interneta
	// Telemetrija: je li na čvoru upisan račun kojim se smije čitati, i koji
	// je to račun. Bez njega sklopka na kartici stoji zasivljena.
	TelemetrijaMoguca    bool
	TelemetrijaRacun     string
	PragoviQ             []PragProtok // isti pragovi iskazani u protoku
	ImaProtok            bool         // ima li ijedan prag protok, pa tablica treba stupac
	BrojOcitanja         int          // koliko je očitanja upisano na letvi — za upozorenje pri brisanju
	BrojOcitanjaNepoznat bool         // brojanje očitanja nije uspjelo — brisanje se ne nudi
	PragoviKote          []PragKota   // isti pragovi kao apsolutna kota vodne plohe
	// Sazeto sklapa zabilježene ekstreme. Na kartici letve su predmet i stoje
	// otvoreni, pa ostaje netočno; polje postoji da zajednički predložak radi
	// s objema stranicama.
	Sazeto            bool
	Karta             KartaPostavke             // izvor pločica za kartu položaja
	NizID             int64                     // koji je niz odabran
	Spojevi           []models.SpojDoseg        // spojeni nizovi: jedan satni, jedan dnevni
	Sada              *models.SpojenaVrijednost // zadnja vrijednost spojenog niza
	Sazetak           []models.SazetakVelicine  // jedan redak po veličini
	ArhivaPogled                                // povijest iz arhive na historijatu letve
	Crtez             *KoritoCrtez              // korito s vodom u njemu
	CrtezUzak         *KoritoCrtez              // isti presjek u obliku za telefon
	Zadnji            *models.HidroTocka        // zadnja vrijednost iz arhive
	ZadnjiProtok      float64                   // preračunat iz krivulje
	ZadnjiProtokIzvan bool                      // vodostaj je izvan umjerenog raspona krivulje
	ZadnjiIzvor       string
	WaterRegistry     []models.Watercourse
	CanEdit           bool
	CanRecord         bool // smije li upisati očitanje
	// UpisUzIzvor: tuđa letva, a osoba smije upisati jedno očitanje uz izvor
	UpisUzIzvor bool
	// UnosUArhivu: osoba smije uređivati letvu, a ovaj čvor drži njezine
	// izvorne datoteke, pa kartica nudi gumb „Unos u arhivu” (Odluke
	// (30. 10. 2026.), 5)
	UnosUArhivu      bool
	LetvaStranica    string // koja je stranica letve otvorena: kartica, ocitanja, historijat
	HistorijatPrazan bool   // letva još nema ništa od onoga što historijat pokazuje
	// Sektori i područja koji letvu prate (Odluke (8. 10. 2026.), pitanje 8):
	// izbor u obrascu i nazivi upisanih na kartici
	IzborPracenja []SektorPracenja
	Pracenje      []string
	// KrajnostiIzNiza su najviše i najniže što program ima u podacima. Stoje uz
	// zabilježene ekstreme, ne umjesto njih: zabilježeni je tvrdnja s
	// podrijetlom, ovo je najveće što u nizu stoji.
	KrajnostiIzNiza []models.KrajnostIzNiza
	// KrajnostiIzostavljeno kaže koliko očitanja krajnosti iz očitanja nisu
	// uzele jer su kvar mjernog uređaja ili čekaju ručno očitanje
	// (service.KrajnostiBezKvara); prazno kad nisu izostavile nijedno.
	KrajnostiIzostavljeno string
	// VisiVrh je kulminacija koju pojedinačna dojava drži iznad spojenog niza.
	// Stoji uz krajnosti kao upozorenje, ne kao vrijednost za upis.
	VisiVrh        *models.VisiVrh
	PostojecaLetva *models.Station
	IsEdit         bool
	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	ViewAsBanner
}

// SetPageTemplates daje rukovatelju predloške stranica i servise koje one trebaju
func (h *StationsHandler) SetPageTemplates(detail, form, historijat, histObrazac *template.Template,
	sections *service.SectionService, waters *service.WatercourseService) {
	h.tmplDetail = detail
	h.tmplForm = form
	h.tmplHistorijat = historijat
	h.tmplHistObrazac = histObrazac
	h.sectionService = sections
	h.watercourseService = waters
}

// SetArhiva daje rukovatelju hidrološku arhivu. Uzima se dohvatnik, a ne sama
// arhiva: poslužitelj se sastavlja prije nego što se arhiva otvori, pa bi
// vrijednost predana pri sastavljanju zauvijek ostala prazna.
//
// Arhive smije i ne biti — čvor koji je nije preuzeo prikazuje letvu bez
// povijesti.
func (h *StationsHandler) SetArhiva(f func() *repository.ArhivaRepository) {
	h.arhiva = f
}

// arh vraća arhivu ako je ima
func (h *StationsHandler) arh() *repository.ArhivaRepository {
	if h.arhiva == nil {
		return nil
	}
	return h.arhiva()
}

// SetUnosUArhivu daje provjeru drži li ovaj čvor izvorne datoteke letve:
// samo tada kartica nudi unos u arhivu
func (h *StationsHandler) SetUnosUArhivu(uStablu func(letva string) bool) { h.uStablu = uStablu }

// SetKarta daje rukovatelju izvor pločica za kartu položaja letve. Uzima se
// dohvatnik, a ne sama vrijednost: poslužitelj se sastavlja i rute se
// registriraju prije nego što se postavke pročitaju, pa bi vrijednost predana
// pri sastavljanju zauvijek ostala prazna. Isto kao kod arhive.
func (h *StationsHandler) SetKarta(f func() KartaPostavke) { h.karta = f }

// SetReadingService daje rukovatelju pravo upisa očitanja, da zajednički
// izbornik letve pokaže isti gumb kao i stranica očitanja.
func (h *StationsHandler) SetReadingService(s *service.ReadingService) { h.readingService = s }

// SetJavniUvoz daje rukovatelju uvoznika javnih vodostaja, za popis postaja u obrascu
func (h *StationsHandler) SetJavniUvoz(f func() *javnivodostaji.Uvoznik) { h.javni = f }

// SetHidroView daje rukovatelju spremište računa za Geolux HydroView i ključ
// kojim se lozinke zaključavaju. Bez toga kartica ne nudi upis računa, a
// letva koja je na tom sustavu javlja da račun nije upisan.
func (h *StationsHandler) SetHidroView(racuni func() *repository.HidroViewRepository, kljuc func() []byte) {
	h.hidroviewRacuni, h.hidroviewKljuc = racuni, kljuc
}

// SetPaket daje rukovatelju sve što treba za pakete historijata: gdje arhiva
// stoji, kako se čvor zove i kako se paket ugrađuje.
func (h *StationsHandler) SetPaket(put func() string, cvor func() string,
	ugradi func(*arhiva.Sadrzaj) error, tmpl *template.Template) {
	h.arhivaPutFn, h.cvorFn, h.ugradi, h.tmplPaket = put, cvor, ugradi, tmpl
}

// SetPaketiDir kazuje gdje stoji katalog izdanja. Bez njega izvoz i dalje radi,
// samo svaki paket izlazi kao prvo izdanje.
func (h *StationsHandler) SetPaketiDir(f func() string) { h.paketiDirFn = f }

// SetIspravci daje rukovatelju pohranu ispravaka arhive; bez nje se arhiva i
// dalje prikazuje, samo bez ispravaka.
func (h *StationsHandler) SetIspravci(f func() *repository.IspravakRepository) {
	h.ispravci = f
}

// SetBiljeske daje rukovatelju bilješke uz arhivske vrijednosti.
func (h *StationsHandler) SetBiljeske(f func() *repository.BiljeskaRepository) {
	h.biljeske = f
}

// SetSektor daje rukovatelju zapis sektora, iz kojeg se gradi memorandum na
// izvješću. Dohvatnik iz istog razloga kao kod karte.
func (h *StationsHandler) SetSektor(f func(ctx context.Context, id string) *models.Sector) {
	h.sektor = f
}

// SetEpisodeService daje rukovatelju epizode obrane, da se na kartici letve
// vidi tko je sve po njoj u obrani.
func (h *StationsHandler) SetEpisodeService(episodes *service.EpisodeService) {
	h.episodeService = episodes
}

func (h *StationsHandler) pageData(r *http.Request) StationPageData {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	return StationPageData{
		CurrentUser:    currUser,
		Permissions:    perms,
		SuccessMessage: r.URL.Query().Get("success"),
		ErrorMessage:   r.URL.Query().Get("error"),
		ActiveNav:      "stations",
		ViewAsBanner:   viewBanner(r),
	}
}

// canEditStation: smije li osoba mijenjati letvu, istim pravilom kao servis:
// globalni administrator sve, a uprava i rukovoditelji letvu na dionici koju
// smiju mijenjati
func (h *StationsHandler) canEditStation(perms *models.UserPermissions, st models.Station) bool {
	return perms != nil && h.stationService != nil && h.stationService.ProvjeriIzmjenu(perms, &st) == nil
}

// ShowStation prikazuje jednu postaju s pragovima, kotama i dionicama
func (h *StationsHandler) ShowStation(w http.ResponseWriter, r *http.Request) {
	data, ok := h.podaciLetve(w, r)
	if !ok {
		return
	}
	data.LetvaStranica = "kartica"
	data.Pracenje = h.pracenjeLetve(data.Station)
	data.UnosUArhivu = data.CanEdit && h.uStablu != nil && h.uStablu(data.Station.Code)
	if data.Station.ImaKoordinate() {
		if b, err := json.Marshal(h.stationMapItem(r.Context(), data.Station)); err == nil {
			data.MapStationJSON = template.JS(b)
		}
	}
	if err := h.tmplDetail.ExecuteTemplate(w, "station_detail.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// HistorijatLetve je sve što je na letvi zabilježeno i iz njezina niza
// izračunato. Odvojeno od kartice namjerno: kartica odgovara na pitanje što
// letva jest — gdje stoji, koji su joj pragovi i kota nule — a historijat na
// pitanje što se dogodilo. Prije su oboje stajali na istoj stranici, pa je
// dežurni do pragova dolazio kroz sedam odjeljaka povijesti.
//
// Podaci su isti i skupljaju se istim putem, pa se stranice ne mogu razići.
func (h *StationsHandler) HistorijatLetve(w http.ResponseWriter, r *http.Request) {
	data, ok := h.podaciLetve(w, r)
	if !ok {
		return
	}
	// Arhiva se puni samo ovdje: kartica je operativa i ne treba je, a izvješće
	// bi je platilo bez potrebe.
	if h.arhiva != nil {
		var isp *repository.IspravakRepository
		if h.ispravci != nil {
			isp = h.ispravci()
		}
		var bil *repository.BiljeskaRepository
		if h.biljeske != nil {
			bil = h.biljeske()
		}
		popuniArhivu(r.Context(), r, h.arhiva(), isp, bil, &data.ArhivaPogled, &data.Station)
	}
	data.LetvaStranica = "historijat"
	data.HistorijatPrazan = historijatPrazan(data)
	if err := h.tmplHistorijat.ExecuteTemplate(w, "station_history.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// krajnostiIzSazetka vadi najviši i najniži vodostaj iz arhivskog sažetka.
// Samo vodostaj: zabilježeni ekstrem je vodostaj u centimetrima, pa protok i
// temperatura ovdje nemaju s čime stajati jedno uz drugo.
func krajnostiIzSazetka(sazetak []models.SazetakVelicine) []models.KrajnostIzNiza {
	for _, s := range sazetak {
		if s.Velicina != "vodostaj" {
			continue
		}
		if !s.ImaMjerenih {
			// Letva bez ijednog vlastitog mjerenja: ostaje samo niz, kakav jest.
			return []models.KrajnostIzNiza{
				{Kind: models.ExtremeMax, LevelCm: int(math.Round(s.Max)), OnDate: s.MaxNa,
					Izvor: s.MaxIzvor, Odakle: "arhiva"},
				{Kind: models.ExtremeMin, LevelCm: int(math.Round(s.Min)), OnDate: s.MinNa,
					Izvor: s.MinIzvor, Odakle: "arhiva"},
			}
		}
		// Izmjereno ide prvo — zabilježeni ekstrem letve je ono što je letva
		// zabilježila. Rekonstrukcija se dodaje samo kad seže preko toga: na
		// Batini 797 cm iz 1956. stoji iznad izmjerenih 772 cm iz 2013., i
		// jedno drugo ne zamjenjuje.
		out := []models.KrajnostIzNiza{
			{Kind: models.ExtremeMax, LevelCm: int(math.Round(s.MaxMjeren)), OnDate: s.MaxMjerenNa,
				Izvor: s.MaxMjerenIzvor, Odakle: "arhiva"},
		}
		if s.MaxPreracunat() && s.Max > s.MaxMjeren {
			out = append(out, models.KrajnostIzNiza{Kind: models.ExtremeMax,
				LevelCm: int(math.Round(s.Max)), OnDate: s.MaxNa, Izvor: s.MaxIzvor, Odakle: "arhiva"})
		}
		out = append(out, models.KrajnostIzNiza{Kind: models.ExtremeMin,
			LevelCm: int(math.Round(s.MinMjeren)), OnDate: s.MinMjerenNa,
			Izvor: s.MinMjerenIzvor, Odakle: "arhiva"})
		if s.MinPreracunat() && s.Min < s.MinMjeren {
			out = append(out, models.KrajnostIzNiza{Kind: models.ExtremeMin,
				LevelCm: int(math.Round(s.Min)), OnDate: s.MinNa, Izvor: s.MinIzvor, Odakle: "arhiva"})
		}
		return out
	}
	return nil
}

// krajnostiLetve su najviše i najniže što program ima o letvi: arhivski niz,
// dopunjen operativnim očitanjima kad ona nadmašuju arhivu. Arhiva seže dalje
// unatrag, ali tekuću godinu drži operativa — a val zbog kojeg netko i gleda
// ekstreme događa se upravo u njoj. Kartica ih pokazuje, obrazac nudi na
// preuzimanje; zato nastaju na jednom mjestu. Izostavljeno je rečenica o
// očitanjima izostavljenima kao kvar mjernog uređaja, prazna kad ih nema.
// Kad se kvar ne da provjeriti (sito), krajnosti nema, ni iz arhive, a
// rečenica to kaže (KrajnostiNeProvjerene); kad se ne daju pročitati
// očitanja ili arhiva, rečenica je KrajnostiNeCitaju.
func (h *StationsHandler) krajnostiLetve(ctx context.Context, st models.Station, sazetak []models.SazetakVelicine) (k []models.KrajnostIzNiza, izostavljeno string) {
	arhiva := krajnostiIzSazetka(sazetak)
	k = arhiva
	if h.readingService != nil {
		operativa, kvar, cekaju, najmanje, err := h.readingService.KrajnostiBezKvara(ctx, st.ID.String())
		if errors.Is(err, service.ErrKrajnostiNeCitaju) {
			log.Printf("krajnosti letve %s nisu pročitane: %v", st.Name, err)
			return nil, KrajnostiNeCitaju
		}
		if err != nil {
			log.Printf("krajnosti letve %s nisu provjerene: %v", st.Name, err)
			return nil, KrajnostiNeProvjerene
		}
		k = spojiKrajnosti(arhiva, operativa)
		// Rečenica vrijedi samo kad krajnosti iz očitanja stoje na kartici:
		// uz krajnosti iz arhive izostavljena očitanja ništa ne mijenjaju.
		if len(arhiva) == 0 || slices.ContainsFunc(k, func(x models.KrajnostIzNiza) bool { return x.Odakle == "očitanja" }) {
			izostavljeno = strings.TrimSpace(models.IzostavljenoKaoKvar(kvar, najmanje) + " " + models.IzostavljenoKaoCekanje(cekaju, najmanje))
		}
	}
	return k, izostavljeno
}

// KrajnostiNeProvjerene stoji uz letvu umjesto najvišeg i najnižeg
// vodostaja kad se ne da provjeriti jesu li očitanja kvar mjernog uređaja.
const KrajnostiNeProvjerene = "Najviši i najniži vodostaj sad se ne daju provjeriti."

// visiVrhIzSazetka vadi upozorenje o zaglađenom vrhu, ako ga za vodostaj ima.
func visiVrhIzSazetka(sazetak []models.SazetakVelicine) *models.VisiVrh {
	for _, s := range sazetak {
		if s.Velicina == "vodostaj" {
			return s.Visi
		}
	}
	return nil
}

// spojiKrajnosti dodaje operativnu krajnost samo kad nadmašuje arhivsku ili
// kad arhive nema. Ovogodišnji vrh koji je daleko ispod rekorda nije krajnost
// nego šum: uz "najviši 797 cm" ne treba stajati "najviši -55 cm".
func spojiKrajnosti(arhiva, operativa []models.KrajnostIzNiza) []models.KrajnostIzNiza {
	naslijedeno := map[string]models.KrajnostIzNiza{}
	for _, k := range arhiva {
		if p, ima := naslijedeno[k.Kind]; ima && p.JeMjerena() {
			continue // izmjereno je mjerilo; rekonstrukcija ga ne nadglasava
		}
		naslijedeno[k.Kind] = k
	}
	out := append([]models.KrajnostIzNiza(nil), arhiva...)
	for _, k := range operativa {
		a, ima := naslijedeno[k.Kind]
		if ima {
			if k.Kind == models.ExtremeMax && k.LevelCm <= a.LevelCm {
				continue
			}
			if k.Kind == models.ExtremeMin && k.LevelCm >= a.LevelCm {
				continue
			}
		}
		out = append(out, k)
	}
	return out
}

// historijatPrazan javlja da letva još nema ništa od onoga što historijat
// pokazuje. Ekstremi se ne broje — oni su na kartici, a praznina se mjeri onim
// što je na ovoj stranici.
func historijatPrazan(d StationPageData) bool {
	return !d.Station.ImaPovratne() && len(d.Station.ZeroDatumHistory) == 0 &&
		len(d.Spojevi) == 0 && len(d.ValoviPragovi) == 0 && len(d.Episodes) == 0
}

// ObrazacHistorijata uređuje ono što historijat prikazuje. Odvojen od obrasca
// kartice iz istog razloga iz kojeg su i stranice odvojene — i zato što obrazac
// prenosi samo svoja polja, pa spremanje jednoga ne dira ono što uređuje drugi.
func (h *StationsHandler) ObrazacHistorijata(w http.ResponseWriter, r *http.Request) {
	data, ok := h.podaciLetve(w, r)
	if !ok {
		return
	}
	if !h.canEditStation(data.Permissions, data.Station) {
		http.Error(w, "Nemaš pravo uređivati ovu letvu", http.StatusForbidden)
		return
	}
	data.IsEdit = true
	data.ReturnLevelsJSON = jsonZaObrazac(data.Station.ReturnLevels)
	data.ZeroDatumHistoryJSON = jsonZaObrazac(data.Station.ZeroDatumHistory)
	data.OgradeNizaJSON = jsonZaObrazac(data.Station.OgradeNiza)
	if err := h.tmplHistObrazac.ExecuteTemplate(w, "station_history_form.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// jsonZaObrazac pretvara popis u JS literal za obrazac; prazan popis je "[]",
// da skripta u obrascu ne mora nagađati.
func jsonZaObrazac(v any) template.JS {
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" {
		return template.JS("[]")
	}
	return template.JS(b)
}

// podaciLetve prikuplja sve o jednoj letvi: registar, arhivu, korito, krivulje
// i valove obrane. Isti se podaci prikazuju na kartici i sastavljaju u
// izvješće — kad bi svaki skupljao svoje, dokument i stranica razišli bi se
// prvom idućom izmjenom, a nitko ne bi znao koji od njih laže.
//
// Vraća ok=false kad je odgovor već poslan (nema postaje, nema prava).
func (h *StationsHandler) podaciLetve(w http.ResponseWriter, r *http.Request) (StationPageData, bool) {
	ctx := r.Context()
	data := h.pageData(r)

	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return data, false
	}
	st, err := h.stationService.GetStation(ctx, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return data, false
	}
	if st == nil {
		http.NotFound(w, r)
		return data, false
	}
	data.Station = *st
	data.CanEdit = h.canEditStation(data.Permissions, *st)
	if h.readingService != nil {
		p := h.readingService.PravaNaLetvu(data.Permissions, st)
		data.CanRecord, data.UpisUzIzvor = p.Upisuje, p.UzIzvor
	}
	h.ucitajBrojOcitanja(ctx, &data, st.ID)
	if h.karta != nil {
		data.Karta = h.karta()
	}

	if h.sectionService != nil {
		for _, code := range st.SectionCodes {
			if sec, err := h.sectionService.GetSectionWithDetails(code); err == nil && sec != nil {
				data.Sections = append(data.Sections, *sec)
			}
		}
	}
	data.Episodes = h.obraneLetve(ctx, *st)
	// Hidrološka arhiva: nizovi, karakteristične vrijednosti, korito i krivulje.
	// Sve se računa iz arhive; skupi izračuni pamte se samo dok se datoteka
	// arhive ne promijeni, pa se brojevi ne mogu razići s podacima iz kojih
	// su nastali.
	if a := h.arh(); a != nil && st.Code != "" {
		data.Nizovi, _ = a.Nizovi(ctx, st.Code)
		data.Profili, _ = a.Profili(ctx, st.Code)
		data.Krivulje, _ = a.Krivulje(ctx, st.Code)
		if len(data.Profili) > 0 {
			// Presjek se sastavlja od svih snimaka: novija ima prednost, a
			// starija popunjava ono što novija ne pokriva. Snimke se prije
			// toga svode na zajedničku stacionažu — Batinina iz 2020. počinje
			// 104,5 m desno od one iz 2010.
			spoj := models.SpojiProfile(data.Profili)
			data.Profil = &spoj
		}
		data.Sazetak, _ = a.SazetakZapamcen(ctx, st.Code)     // bez arhive taj dio stranice ostaje prazan
		data.Spojevi, _ = a.SpojDoseziZapamceni(ctx, st.Code) // bez arhive taj dio stranice ostaje prazan
		data.Sada, _ = a.SpojZadnje(ctx, st.Code, "vodostaj", "satni")
		if data.Sada == nil {
			data.Sada, _ = a.SpojZadnje(ctx, st.Code, "vodostaj", "dnevni")
		}
		data.NizID = odabraniNiz(r, data.Nizovi)
		if data.NizID > 0 {
			data.Pregled, _ = a.PregledZapamcen(ctx, data.NizID) // bez arhive taj dio stranice ostaje prazan
		}
		if data.Sada != nil {
			data.Zadnji = &models.HidroTocka{Kad: data.Sada.Kad, Vrijednost: data.Sada.Vrijednost}
			data.ZadnjiIzvor = data.Sada.Izvor
		}
		if data.Zadnji != nil {
			cm := int(data.Zadnji.Vrijednost)
			if data.Profil != nil {
				data.Crtez = crtajKoritoP(*data.Profil, cm, sirokoKoritoM.uSustavu(*st))
				data.CrtezUzak = crtajKoritoP(*data.Profil, cm, uskoKoritoM.uSustavu(*st))
			}
			dan := data.Zadnji.Kad.Format("2006-01-02")
			for _, k := range data.Krivulje {
				if k.VrijediOd <= dan && (k.VrijediDo == "" || dan <= k.VrijediDo) {
					if q, izvan, ok := k.ProtokProsiren(cm); ok {
						data.ZadnjiProtok, data.ZadnjiProtokIzvan = q, izvan
					}
					break
				}
			}
		}
	}

	if data.CanEdit && h.watercourseService != nil {
		if waters, err := h.watercourseService.ListWatercourses(ctx, "", "", false); err == nil {
			data.WaterRegistry = waters
		}
	}

	// Valovi obrane iz cijelog niza: kada bi po vodostaju počelo i završilo
	// koje stanje i koliko je trajalo. Računa se iz mjerenja, ne iz proglašenih
	// obrana — odgovara na pitanje što bi po vodostaju bilo, ne što je odlučeno.
	data.ValoviPragovi = data.Station.PragoviObrane()
	if a := h.arh(); a != nil && len(data.ValoviPragovi) > 0 {
		svi, niz := h.valovi.Valovi(ctx, a, st.Code, data.ValoviPragovi)
		data.ValoviNiz = niz
		data.ValoviSvi = svi
		data.ValoviZbroj = models.ZbrojValova(svi, data.ValoviPragovi)
		// vlastiti parametar, da listanje valova ne pomiče ostale popise
		data.ValoviPager = pagerZa(r, "val", len(svi), valovaPoStranici)
		if od := data.ValoviPager.Odmak(); od < len(svi) {
			do := od + valovaPoStranici
			if do > len(svi) {
				do = len(svi)
			}
			data.Valovi = svi[od:do]
		}
	}

	// Stupnjevi obrane iskazani u protoku i u apsolutnoj koti vodne plohe.
	// Računa se tek ovdje, kad su krivulje već dohvaćene iz arhive — a prije
	// iscrtavanja, jer predložak dobiva presliku podataka i ono što se upiše
	// poslije njega nikamo ne stiže. Razliku visinskih sustava predložak zato
	// i traži od same postaje, da o ovom redoslijedu uopće ne ovisi.
	data.KrajnostiIzNiza, data.KrajnostiIzostavljeno = h.krajnostiLetve(ctx, *st, data.Sazetak)
	data.VisiVrh = visiVrhIzSazetka(data.Sazetak)
	data.PragoviQ = pragoviUProtoku(data.Station, data.Krivulje)
	data.PragoviKote = sProtokom(pragoviUKotama(data.Station), data.PragoviQ)
	data.ImaProtok = imaProtok(data.PragoviKote)
	return data, true
}

// ucitajBrojOcitanja upisuje broj očitanja letve za upozorenje prije brisanja;
// kad brojanje ne uspije, označava ga nepoznatim da se brisanje ne nudi.
func (h *StationsHandler) ucitajBrojOcitanja(ctx context.Context, data *StationPageData, id uuid.UUID) {
	n, err := h.stationService.BrojOcitanja(ctx, id)
	if err != nil {
		log.Printf("kartica letve %s: brojanje očitanja: %v", id, err)
		data.BrojOcitanjaNepoznat = true
		return
	}
	data.BrojOcitanja = n
}

// obraneLetve vraća obrane vođene po letvi. Ista letva mjerodavna je za više
// dionica — Batina za cijelo BP 34 — pa se vide obrane svih njih, svaka sa
// svojim stupnjem. Greška čitanja ne ruši stranicu letve, ali ide u dnevnik:
// do 13. 10. 2026. stranica ju je prešutjela, pa se dugo nije vidjelo da upit
// ne radi i da obrana nema ni na jednoj letvi.
func (h *StationsHandler) obraneLetve(ctx context.Context, st models.Station) []models.DefenseEpisode {
	if h.episodeService == nil {
		return nil
	}
	obrane, err := h.episodeService.ByStation(ctx, st.ID.String(), 50)
	if err != nil {
		log.Printf("obrane letve %s nisu pročitane: %v", st.Name, err)
	}
	return obrane
}

// ShowStationForm prikazuje obrazac za novu postaju ili izmjenu postojeće
func (h *StationsHandler) ShowStationForm(w http.ResponseWriter, r *http.Request) {
	data := h.pageData(r)

	if raw := r.PathValue("id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		st, err := h.stationService.GetStation(r.Context(), id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if st == nil {
			http.NotFound(w, r)
			return
		}
		if !h.canEditStation(data.Permissions, *st) {
			http.Error(w, "Nemaš pravo uređivati ovu letvu", http.StatusForbidden)
			return
		}
		data.Station = *st
		data.IsEdit = true
	} else if !data.Permissions.MijenjaRegistarIgdje() && len(data.Permissions.RegistarDionice) == 0 {
		http.Error(w, "Nemaš pravo dodavati letve", http.StatusForbidden)
		return
	}

	// Registar vodotoka za pridruživanje. Uređivanje ga sprema zasebnim
	// obrascem, a nova letva u istom upisu (vodotokIzRegistra).
	if h.watercourseService != nil {
		if waters, err := h.watercourseService.ListWatercourses(r.Context(), "", "", false); err == nil {
			data.WaterRegistry = waters
		}
	}

	// Krajnosti iz podataka obrazac nudi na preuzimanje. Obrazac ne prolazi
	// kroz podaciLetve, pa ih ovdje treba dohvatiti — samo pri uređivanju:
	// nova letva još nema ni šifru pod kojom bi arhiva stajala.
	if data.IsEdit {
		var sazetak []models.SazetakVelicine
		if a := h.arh(); a != nil && data.Station.Code != "" {
			sazetak, _ = a.SazetakZapamcen(r.Context(), data.Station.Code) // bez arhive taj dio stranice ostaje prazan
		}
		data.KrajnostiIzNiza, _ = h.krajnostiLetve(r.Context(), data.Station, sazetak)
	}
	data.KrajnostiIzNizaJSON = jsonZaObrazac(data.KrajnostiIzNiza)
	data.ExtremesJSON = template.JS("[]")
	if b, err := json.Marshal(data.Station.Extremes); err == nil && len(data.Station.Extremes) > 0 {
		data.ExtremesJSON = template.JS(b)
	}
	data.ReturnLevelsJSON = template.JS("[]")
	if b, err := json.Marshal(data.Station.ReturnLevels); err == nil && len(data.Station.ReturnLevels) > 0 {
		data.ReturnLevelsJSON = template.JS(b)
	}
	data.ZeroDatumHistoryJSON = template.JS("[]")
	if b, err := json.Marshal(data.Station.ZeroDatumHistory); err == nil && len(data.Station.ZeroDatumHistory) > 0 {
		data.ZeroDatumHistoryJSON = template.JS(b)
	}
	if h.javni != nil {
		if u := h.javni(); u != nil {
			data.JavnePostaje = u.Postaje(r.Context())
		}
	}
	data.TelemetrijaRacun = h.racunHidroView(r.Context(), data.Station.Code)
	data.TelemetrijaMoguca = data.TelemetrijaRacun != ""
	data.IzborPracenja = izborPracenja(h.sektoriIPodrucja())
	data.PostojecaLetva = h.postojecaLetvaObrasca(r, data)
	if err := h.tmplForm.ExecuteTemplate(w, "station_form.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// postojecaLetvaObrasca vraća postojeću letvu kad je unos nove odbijen jer
// letva s tom šifrom već postoji, a osoba je smije vidjeti.
func (h *StationsHandler) postojecaLetvaObrasca(r *http.Request, data StationPageData) *models.Station {
	if data.IsEdit || data.ErrorMessage == "" || !smijeVidjetiLetvu(r) {
		return nil
	}
	id, err := uuid.Parse(strings.TrimSpace(r.URL.Query().Get("postojeca")))
	if err != nil {
		return nil
	}
	st, err := h.stationService.GetStation(r.Context(), id)
	if err != nil {
		return nil
	}
	return st
}

// racunHidroView javlja kojim se računom ova letva smije čitati s
// telemetrije; prazno kad račun nije upisan. Lozinka se ne čita.
func (h *StationsHandler) racunHidroView(ctx context.Context, letva string) string {
	if h.hidroviewRacuni == nil {
		return ""
	}
	repo := h.hidroviewRacuni()
	if repo == nil {
		return ""
	}
	r, err := repo.Racun(ctx, letva)
	if err != nil || r == nil {
		return ""
	}
	return r.Korisnik
}

// odabraniNiz bira niz čije se karakteristične vrijednosti prikazuju: onaj iz
// upita, inače najpouzdaniji vodostaj koji letva ima.
func odabraniNiz(r *http.Request, nizovi []models.HidroNiz) int64 {
	if s := r.URL.Query().Get("niz"); s != "" {
		if id, err := strconv.ParseInt(s, 10, 64); err == nil {
			for _, n := range nizovi {
				if n.ID == id {
					return id
				}
			}
		}
	}
	for _, n := range nizovi {
		if n.Velicina == "vodostaj" {
			return n.ID
		}
	}
	if len(nizovi) > 0 {
		return nizovi[0].ID
	}
	return 0
}

// PragProtok je jedan stupanj obrane iskazan i u vodostaju i u protoku.
type PragProtok struct {
	Naziv string
	Cm    int
	Q     float64
}

// pragoviUProtoku prevodi pragove obrane u protok krivuljom koja danas vrijedi.
// Bez krivulje se ne vraća ništa: pogađati prag u protoku bilo bi izmišljanje.
func pragoviUProtoku(st models.Station, krivulje []models.HQKrivulja) []PragProtok {
	k := krivuljaZa(krivulje, time.Now())
	if k == nil {
		return nil
	}
	var out []PragProtok
	for _, t := range []struct {
		t models.Threshold
		n string
	}{
		{st.Prep, "Pripremno stanje"},
		{st.Regular, "Redovna obrana"},
		{st.Emergency, "Izvanredna obrana"},
		{st.State, "Izvanredno stanje"},
	} {
		if !t.t.IsUsable() {
			continue
		}
		q, ok := k.Protok(*t.t.Cm)
		if !ok {
			continue
		}
		out = append(out, PragProtok{Naziv: t.n, Cm: *t.t.Cm, Q: q})
	}
	return out
}

// PragKota je jedan stupanj obrane iskazan kao apsolutna kota vodne plohe, i
// — kad letva ima krivulju — u protoku. Sve tri mjere istog praga stoje u
// jednom retku: ista brojka ponovljena u dvije tablice traži od čitatelja da
// ih sam spaja po nazivu stupnja.
type PragKota struct {
	Faza  models.DefensePhase // za boju pilule
	Naziv string
	Cm    int
	Tekst string // prag s jedinicom, „350 cm” ili „112,50 m n. J. m.”
	Kote  []models.KotaVode
	Q     *float64 // protok po danas važećoj krivulji; nil kad ga nema
}

// ImaProtok javlja treba li tablici stupac protoka.
func imaProtok(p []PragKota) bool {
	for _, x := range p {
		if x.Q != nil {
			return true
		}
	}
	return false
}

// sProtokom veže protok uz prag u koti. Veže se po centimetrima, ne po
// nazivu: naziv je tekst za prikaz i mijenja se, a prag je brojka.
func sProtokom(kote []PragKota, q []PragProtok) []PragKota {
	po := make(map[int]float64, len(q))
	for _, x := range q {
		po[x.Cm] = x.Q
	}
	for i := range kote {
		if v, ok := po[kote[i].Cm]; ok {
			kote[i].Q = &v
		}
	}
	return kote
}

// pragoviUKotama prevodi pragove obrane u apsolutnu visinu vodne plohe, u
// svakom visinskom sustavu koji letva ima. Po tome se na terenu mjeri koliko
// obranu treba nadvisiti.
// Letva bez kote nule i dalje daje redak po pragu, samo bez kota: prag postoji
// i prikazuje se, a apsolutna visina se bez kote nule ne može izračunati.
func pragoviUKotama(st models.Station) []PragKota {
	var out []PragKota
	for _, t := range []struct {
		t models.Threshold
		f models.DefensePhase
	}{
		{st.Prep, models.PhasePrep},
		{st.Regular, models.PhaseRegular},
		{st.Emergency, models.PhaseEmergency},
		{st.State, models.PhaseState},
	} {
		if !t.t.IsUsable() {
			continue
		}
		p := PragKota{Faza: t.f, Naziv: t.f.Label(), Cm: *t.t.Cm, Tekst: brojHR(*t.t.Cm) + " cm"}
		uKoti := models.JeKota(p.Cm)
		if uKoti {
			p.Tekst = models.KotaTekst(p.Cm)
		}
		if st.ImaKotuNule() && !uKoti {
			p.Kote = st.Kote(*t.t.Cm)
		}
		out = append(out, p)
	}
	return out
}
