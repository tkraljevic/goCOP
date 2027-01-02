package web

import (
	"context"
	"html/template"
	"log"
	"net/http"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjenarijecima"
	"gocop/internal/vektorskakarta"
)

// Nadzorna ploča sinkronizacije: tko je na mreži, koliko ih odgovara, s kim
// je zadnja razmjena uspjela, tko zaostaje i što ne štima. Brojke skuplja
// peers.Status; stranica ih samo prikazuje i osvježava.

type SyncHandler struct {
	peers *peers.Service
	tmpl  *template.Template
	// dohvatljivost je blok Dohvatljivost (provjera_veze.go); čita stanje
	// poslužitelja u trenutku zahtjeva
	dohvatljivost func() *DohvatljivostPrikaz
	// gumbProvjere je gumb Provjeri vezu u bloku Dohvatljivost; ovisi o tome
	// odakle je zahtjev (Server.gumbProvjereVeze)
	gumbProvjere func(*http.Request) *ProvjeraVezePrikaz
	// mjeriMrezu je mjerenje mreže ovog računala uz provjeru veze s
	// računalom (provjera_racunala.go); nil: ne mjeri se
	mjeriMrezu func(context.Context) *ProvjeraVeze
	// provjeriVezuS je peers.ProvjeriVezuS; test zadaje svoj ishod
	provjeriVezuS func(context.Context, string) (peers.ProvjeraRacunala, error)
	provjera      zadnjaSRacunalom
	// prava su potvrde primljenih promjena prava (sinkronizacija_prava.go);
	// nil: bloka nema
	prava *potvrdePrava
	// znanjeKarte je karta bez interneta ovog računala za ključ karta u
	// stanju (prijenos karte, Znanje); nil: ključa nema
	znanjeKarte func() *vektorskakarta.ZnanjeKarte
	// ispravaka je koliko ispravaka čeka pregled (nestali_ispravci.go); nil:
	// ne javlja se
	ispravaka func(context.Context) int
}

func NewSyncHandler(peersSvc *peers.Service, tmpl *template.Template) *SyncHandler {
	return &SyncHandler{peers: peersSvc, tmpl: tmpl, provjeriVezuS: peersSvc.ProvjeriVezuS}
}

type SyncPageData struct {
	CurrentUser    *models.User
	Permissions    *models.UserPermissions
	Status         *peers.Status
	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	// Odbijeno je zapis odbijenih i djelomično razumljenih poruka (G7),
	// samo za administratora
	Odbijeno       []RedakOdbijenog
	OdbijenoGreska string
	// Dohvatljivost je mreža ovog računala za WEB sync, samo za administratora
	Dohvatljivost *DohvatljivostPrikaz
	// ProvjeraVeze je gumb Provjeri vezu u bloku Dohvatljivost (Odluke
	// (30. 10. 2026.), 3); nil kad ga program ne nudi
	ProvjeraVeze *ProvjeraVezePrikaz
	// ProvjeraRacunala je provjera veze s računalom, samo za administratora
	ProvjeraRacunala *ProvjeraRacunalaPrikaz
	// Prava su primljene promjene prava koje čekaju potvrdu, samo za
	// globalnog administratora (Odluke (30. 10. 2026.), 1)
	Prava *PravaPrikaz
	// Ispravci je upozorenje na ispravke koji se ne vide, samo za globalnog
	// administratora; prazno kad ih nema
	Ispravci string
	ViewAsBanner
}

// ShowDashboard prikazuje nadzornu ploču sinkronizacije
func (h *SyncHandler) ShowDashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)
	data := SyncPageData{
		CurrentUser: currUser, Permissions: perms, ActiveNav: "sync", ViewAsBanner: viewBanner(r),
		SuccessMessage: r.URL.Query().Get("success"), ErrorMessage: r.URL.Query().Get("error"),
	}
	st, err := h.peers.Status(ctx, false)
	if err != nil {
		log.Printf("razmjena: stanje se ne da pročitati: %v", err)
		data.ErrorMessage = "Stanje razmjene se ne da pročitati. Osvježi stranicu. Ako se ponovi, razlog je u dnevniku programa."
	}
	razmjenarijecima.Popuni(st)
	data.Status = st
	h.dodajOdbijeno(r.Context(), perms, &data)
	h.dodajDohvatljivost(r, &data)
	h.dodajProvjeruRacunala(r, &data)
	h.dodajPrava(r, &data)
	h.dodajIspravke(ctx, &data)
	if err := h.tmpl.ExecuteTemplate(w, "sinkronizacija.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// dodajIspravke upozori globalnog administratora na ispravke koji se ne vide
func (h *SyncHandler) dodajIspravke(ctx context.Context, data *SyncPageData) {
	if data.Permissions == nil || !data.Permissions.IsGlobalAdmin || h.ispravaka == nil {
		return
	}
	if n := h.ispravaka(ctx); n > 0 {
		data.Ispravci = glavnoIspravaka(n)
	}
}

// dodajDohvatljivost puni blok Dohvatljivost s gumbom Provjeri vezu, samo
// za administratora
func (h *SyncHandler) dodajDohvatljivost(r *http.Request, data *SyncPageData) {
	if data.Permissions == nil || !data.Permissions.IsGlobalAdmin || h.dohvatljivost == nil {
		return
	}
	data.Dohvatljivost = h.dohvatljivost()
	if h.gumbProvjere != nil {
		data.ProvjeraVeze = h.gumbProvjere(r)
	}
}

// HandleStatus vraća stanje kao JSON; uz ?lan=1 pita i lokalnu mrežu
func (h *SyncHandler) HandleStatus(w http.ResponseWriter, r *http.Request) {
	st, err := h.peers.Status(r.Context(), r.URL.Query().Get("lan") == "1")
	if err != nil {
		log.Printf("razmjena: stanje se ne da pročitati: %v", err)
		http.Error(w, "Stanje razmjene se ne da pročitati. Razlog je u dnevniku programa.", http.StatusInternalServerError)
		return
	}
	writeJSON(w, h.zaPrikaz(r, st))
}

// stanjeZaPrikaz je stanje sinkronizacije za stranicu. Administrator uz
// njega dobije pokušaje spajanja po adresi, a drugi korisnik s modulom
// Administracija stanje bez adresa i bez sirovih grešaka, koje nose adrese
// (plan WEB synca, F1). Karta je karta bez interneta ovog računala, za
// usporedbu s drugima; razmjena za nju ne zna, pa je dodaje web, iza svih
// ključeva stanja, kao prije kad je bila zadnje polje stanja.
type stanjeZaPrikaz struct {
	*peers.Status
	Karta    *vektorskakarta.ZnanjeKarte        `json:"karta,omitempty"`
	Pokusaji map[string][]peers.PokusajSpajanja `json:"pokusaji,omitempty"`
}

func (h *SyncHandler) zaPrikaz(r *http.Request, st *peers.Status) stanjeZaPrikaz {
	if st == nil {
		return stanjeZaPrikaz{}
	}
	razmjenarijecima.Popuni(st)
	bezTekstaBaze(st)
	var karta *vektorskakarta.ZnanjeKarte
	if h.znanjeKarte != nil {
		karta = h.znanjeKarte()
	}
	if !jeAdministrator(r) {
		bezAdresa(st)
		return stanjeZaPrikaz{Status: st, Karta: karta}
	}
	out := stanjeZaPrikaz{Status: st, Karta: karta, Pokusaji: map[string][]peers.PokusajSpajanja{}}
	for _, p := range st.Peers {
		if l := h.peers.PokusajiSpajanja(p.NodeID); len(l) > 0 {
			out.Pokusaji[p.NodeID] = l
		}
	}
	return out
}

// bezAdresa briše iz stanja adrese računala i sirove greške razmjene
func bezAdresa(st *peers.Status) {
	st.LanDiscovered = nil
	for i := range st.Peers {
		p := &st.Peers[i]
		p.Addresses, p.LastSyncNote = nil, ""
		p.State.LastError, p.State.Tailscale, p.State.Naucene = "", nil, nil
	}
}

// HandleSyncAll razmjenjuje sa svim poznatim čvorovima odjednom, po četiri
// istodobno, i vraća ishod po čvoru
func (h *SyncHandler) HandleSyncAll(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	ctx, cancel := kontekstRazmjene(r)
	defer cancel()
	results := ishodiBezTekstaBaze(h.peers.SyncAll(ctx))
	st, _ := h.peers.Status(r.Context(), false)
	writeJSON(w, map[string]any{"success": true, "results": results, "status": h.zaPrikaz(r, st)})
}
