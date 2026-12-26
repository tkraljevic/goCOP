package web

import (
	"context"
	"log"
	"net/http"
	"strconv"

	"gocop/internal/models"
)

// Povezanost ustava i crpnih stanica: na jednoj stranici svi ti objekti s
// vodotocima i letvama obje strane i vezom „u sklopu”, da se mogu provjeriti
// i dopuniti jedan po jedan (Odluke (1. 11. 2026.)).

// RedakPovezanosti je jedan objekt na stranici povezanosti
type RedakPovezanosti struct {
	Objekt         models.Structure
	Vodotok        string // naziv vodotoka prve strane (uzvodno, kanal)
	VodotokDruge   string // naziv vodotoka druge strane
	Letva          string
	LetvaDruge     string
	USklopu        string // crpna stanica u čijem je sklopu ustava
	MozeUredjivati bool
}

// Nepotpun: nedostaje nešto što objekt treba za očitanje obje strane
func (r RedakPovezanosti) Nepotpun() bool {
	return r.Vodotok == "" || r.VodotokDruge == "" || r.Letva == "" || r.LetvaDruge == ""
}

// PovezanostPageData je stranica povezanosti
type PovezanostPageData struct {
	CurrentUser         *models.User
	Permissions         *models.UserPermissions
	Redovi              []RedakPovezanosti
	Areas               []models.Area
	Podrucje            int
	Nepotpunih          int
	VodotociNeprocitani bool
	LetveNeprocitane    bool
	CrpneNeprocitane    bool
	UstaveNeprocitane   bool
	// CipoviPodrucja su „Sva” i branjena područja koja imaju ustavu ili crpnu stanicu
	CipoviPodrucja []CipPopisa
	ActiveNav      string

	SuccessMessage string
	ErrorMessage   string
	ViewAsBanner
}

type ishodPovezanosti struct {
	redovi              []RedakPovezanosti
	vodotociNeprocitani bool
	letveNeprocitane    bool
	crpneNeprocitane    bool
	ustaveNeprocitane   bool
	nedostaje           []string
	ukupno              int
}

// ShowPovezanost prikazuje ustave i crpne stanice s vodotocima i letvama
func (h *StructuresHandler) ShowPovezanost(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, perms := h.base(r)
	podrucje, err := strconv.Atoi(r.URL.Query().Get("area"))
	if err != nil {
		podrucje = 0 // bez izbora ili nečitljivo: sva područja
	}
	data := PovezanostPageData{
		CurrentUser: u, Permissions: perms, Podrucje: podrucje, ActiveNav: "structures", ViewAsBanner: viewBanner(r),
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
	}
	var nedostaje []string
	ukupno := 1
	if a, err := h.userService.ListAreas(""); err == nil {
		data.Areas = a
	} else {
		log.Printf("povezanost objekata: popis područja: %v", err)
		nedostaje = append(nedostaje, "popis područja")
	}
	ishod := h.redoviPovezanosti(ctx, perms, podrucje)
	data.Redovi = ishod.redovi
	data.VodotociNeprocitani, data.LetveNeprocitane = ishod.vodotociNeprocitani, ishod.letveNeprocitane
	data.CrpneNeprocitane, data.UstaveNeprocitane = ishod.crpneNeprocitane, ishod.ustaveNeprocitane
	nedostaje = append(nedostaje, ishod.nedostaje...)
	ukupno += ishod.ukupno
	data.ErrorMessage = spojiPorukuGreske(data.ErrorMessage, porukaNeprocitanih(nedostaje, ukupno > 0 && len(nedostaje) == ukupno))
	data.CipoviPodrucja = cipoviPodrucjaPovezanosti(h.podrucjaSObjektima(ctx), data.Areas, podrucje)
	for _, red := range data.Redovi {
		if red.Nepotpun() {
			data.Nepotpunih++
		}
	}
	if err := h.tmplPovezanost.ExecuteTemplate(w, "povezanost_objekata.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// redoviPovezanosti su crpne stanice pa ustave područja, s nazivima
// vodotoka, letava i crpne stanice umjesto šifri
func (h *StructuresHandler) redoviPovezanosti(ctx context.Context, perms *models.UserPermissions, podrucje int) ishodPovezanosti {
	var out ishodPovezanosti
	vodotoci, okVode := h.mapaVodotoka(ctx)
	if h.vodotociSvc != nil {
		out.ukupno++
		if !okVode {
			out.vodotociNeprocitani = true
			out.nedostaje = append(out.nedostaje, "vodotoci")
		}
	}
	letve, okLetve := h.mapaLetava(ctx)
	out.ukupno++
	if !okLetve {
		out.letveNeprocitane = true
		out.nedostaje = append(out.nedostaje, "letve")
	}
	objekti, okCS, okUstave := h.objektiPovezanosti(ctx, podrucje)
	out.ukupno += 2
	if !okCS {
		out.crpneNeprocitane = true
		out.nedostaje = append(out.nedostaje, "crpne stanice")
	}
	if !okUstave {
		out.ustaveNeprocitane = true
		out.nedostaje = append(out.nedostaje, "ustave")
	}
	out.redovi = h.sloziRedovePovezanosti(perms, objekti, vodotoci, letve)
	return out
}

func (h *StructuresHandler) mapaVodotoka(ctx context.Context) (map[string]string, bool) {
	vodotoci := map[string]string{}
	if h.vodotociSvc == nil {
		return vodotoci, true
	}
	sve, err := h.vodotociSvc.ListWatercourses(ctx, "", "", false)
	if err != nil {
		log.Printf("povezanost objekata: čitanje vodotoka: %v", err)
		return vodotoci, false
	}
	for _, v := range sve {
		vodotoci[v.Code] = v.Name
	}
	return vodotoci, true
}

func (h *StructuresHandler) mapaLetava(ctx context.Context) (map[string]string, bool) {
	letve := map[string]string{}
	sve, err := h.stationService.ListStations(ctx, "", "", "", false)
	if err != nil {
		log.Printf("povezanost objekata: čitanje letava: %v", err)
		return letve, false
	}
	for _, s := range sve {
		letve[s.ID.String()] = s.Name
	}
	return letve, true
}

func (h *StructuresHandler) objektiPovezanosti(ctx context.Context, podrucje int) ([]models.Structure, bool, bool) {
	var objekti []models.Structure
	cs, errCS := h.structureService.List(ctx, "", podrucje, models.StructureKindPumpingStation, "")
	if errCS != nil {
		log.Printf("povezanost objekata: čitanje crpnih stanica: %v", errCS)
	} else {
		objekti = append(objekti, cs...)
	}
	ustave, errU := h.structureService.List(ctx, "", podrucje, models.StructureKindSluice, "")
	if errU != nil {
		log.Printf("povezanost objekata: čitanje ustava: %v", errU)
	} else {
		objekti = append(objekti, ustave...)
	}
	return objekti, errCS == nil, errU == nil
}

func (h *StructuresHandler) sloziRedovePovezanosti(perms *models.UserPermissions, objekti []models.Structure, vodotoci, letve map[string]string) []RedakPovezanosti {
	nazivi := map[string]string{}
	for _, o := range objekti {
		nazivi[o.ID.String()] = o.Name
	}
	redovi := make([]RedakPovezanosti, 0, len(objekti))
	for _, o := range objekti {
		redovi = append(redovi, RedakPovezanosti{
			Objekt: o, Vodotok: vodotoci[o.WatercourseCode], VodotokDruge: vodotoci[o.VodotokDrugeStrane],
			Letva: letve[o.StationID], LetvaDruge: letve[o.StationDownID], USklopu: nazivi[o.USklopuID],
			MozeUredjivati: h.structureService.CanEdit(perms, &o),
		})
	}
	return redovi
}

// imaVodotok: je li šifra vodotoka u ponudi; inače se na obrascu objekta
// prikaže uz napomenu da nije u registru
func imaVodotok(v []models.Watercourse, code string) bool {
	for _, w := range v {
		if w.Code == code {
			return true
		}
	}
	return false
}

func imaLetvu(letve []models.Station, id string) bool {
	for _, s := range letve {
		if s.ID.String() == id {
			return true
		}
	}
	return false
}

func imaObjekt(objekti []models.Structure, id string) bool {
	for _, o := range objekti {
		if o.ID.String() == id {
			return true
		}
	}
	return false
}

func imaPodrucjeUIzboru(podrucja []models.Area, id int) bool {
	for _, a := range podrucja {
		if a.ID == id {
			return true
		}
	}
	return false
}

// najniziZaSifon je najniži vodostaj vanjske strane za vakumiranje sifona;
// čita se samo uz kvačicu „Ima sifon”
func najniziZaSifon(r *http.Request, imaSifon bool) *int {
	if !imaSifon {
		return nil
	}
	return parseThresholdInput(r.FormValue("sifon_min_cm")).Cm
}

// podrucjaSObjektima su branjena područja s barem jednom crpnom stanicom ili
// ustavom, svojom ili koju prate
func (h *StructuresHandler) podrucjaSObjektima(ctx context.Context) map[int]bool {
	ima := map[int]bool{}
	for _, vrsta := range []string{models.StructureKindPumpingStation, models.StructureKindSluice} {
		l, err := h.structureService.List(ctx, "", 0, vrsta, "")
		if err != nil {
			log.Printf("povezanost objekata: područja s objektima (%s): %v", vrsta, err)
			continue
		}
		for _, o := range l {
			ima[o.AreaID] = true
			for _, a := range o.PratePodrucja {
				ima[a] = true
			}
		}
	}
	return ima
}

// cipoviPodrucjaPovezanosti: „Sva” pa područja s objektima, redom popisa područja
// (goCOP-m3, 17d · Registri, 5f)
func cipoviPodrucjaPovezanosti(ima map[int]bool, podrucja []models.Area, izabrano int) []CipPopisa {
	const put = "/registri/povezanost-objekata"
	out := []CipPopisa{{Naziv: "Sva", URL: put, Odabran: izabrano == 0}}
	for _, a := range podrucja {
		if ima[a.ID] {
			out = append(out, CipPopisa{Naziv: models.Terms().AreaShort + " " + strconv.Itoa(a.ID),
				URL: put + "?area=" + strconv.Itoa(a.ID), Odabran: a.ID == izabrano})
		}
	}
	return out
}
