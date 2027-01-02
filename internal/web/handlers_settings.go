package web

import (
	"context"
	"encoding/json"
	"html/template"
	"log"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/ledger"
	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/razmjenarijecima"
	"gocop/internal/ulogecvora"
)

// SettingsHandler je stranica Postavke: ovaj čvor, poznati čvorovi,
// uparivanje, pronalaženje i sinkronizacija
type SettingsHandler struct {
	peers         *peers.Service
	rec           *ledger.Recorder
	tmpl          *template.Template
	postavkeCvora izvorPostavki // gocop.toml: kartice Ovo računalo i Mreža
	// lozinkaRacuna provjerava trenutnu lozinku osobe prije spremanja kopije
	// ključa mreže (AuthService.ProvjeriLozinku; G9b)
	lozinkaRacuna func(uuid.UUID, string) error
}

func NewSettingsHandler(peersSvc *peers.Service, rec *ledger.Recorder, tmpl *template.Template) *SettingsHandler {
	return &SettingsHandler{peers: peersSvc, rec: rec, tmpl: tmpl}
}

type SettingsPageData struct {
	CurrentUser   *models.User
	Permissions   *models.UserPermissions
	NodeID        string
	NodeName      string
	NodeVersion   string
	NodePublicKey string
	SchemaVersion int
	Ports         peers.Ports
	Peers         []peers.Peer
	Self          peers.Peer // vlastiti zapis: javne adrese koje putuju drugima
	Network       *peers.Network
	// RokClanstva i RokOvlasti su rokovi ovog računala (G9a); nil kad ih nema
	RokClanstva, RokOvlasti *peers.Rok
	// KopijaKljuca je kad je ovo računalo spremilo kopiju ključa mreže (G9b);
	// nula kad nije nikad
	KopijaKljuca time.Time
	Members      []peers.Member
	// ClanoviNecitljivi: popis članova se nije dao pročitati
	ClanoviNecitljivi bool
	// Opozivi su po ključu računala opozivi koje ovdje nitko nije potvrdio
	Opozivi        map[string]opozivNaStranici
	Uloge          ulogecvora.Uloge
	Postavke       *PostavkeStranice // postavke ovog čvora iz gocop.toml; nil za ne-administratora
	SuccessMessage string
	ErrorMessage   string
	ActiveNav      string
	// Izvana: stranica je otvorena kroz tunel ili s javne adrese, pa obrasci
	// članstva traže lozinku računa (Odluke (30. 10. 2026.), 1)
	Izvana bool
	ViewAsBanner
}

// AdresaPrijave je https adresa preko koje se djelatnici prijavljuju
// izvana: adresa tunela računala, bez puta (Odluke (18. 11. 2026.),
// Administracija, novo ponašanje 7)
type AdresaPrijave struct{ Racunalo, URL string }

// AdresePrijaveIzvana su adrese za prijavu izvana: https adrese tunela ovog
// i ostalih računala, svaka jednom
func (d SettingsPageData) AdresePrijaveIzvana() []AdresaPrijave {
	var out []AdresaPrijave
	vidjeno := map[string]bool{}
	dodaj := func(racunalo string, adrese []string) {
		for _, a := range adrese {
			u, err := url.Parse(strings.TrimSpace(a))
			if err != nil || u.Scheme != "https" || u.Host == "" {
				continue
			}
			adresa := "https://" + u.Host
			if !vidjeno[adresa] {
				vidjeno[adresa] = true
				out = append(out, AdresaPrijave{Racunalo: racunalo, URL: adresa})
			}
		}
	}
	dodaj(d.Self.Name+" (ovo računalo)", d.Self.Addresses)
	for _, p := range d.Peers {
		ime := p.Name
		if ime == "" {
			ime = p.NodeID
		}
		dodaj(ime, p.Addresses)
	}
	return out
}

func (h *SettingsHandler) ShowSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	currUser, _ := ctx.Value(contextKeyUser).(*models.User)
	perms, _ := ctx.Value(contextKeyPerms).(*models.UserPermissions)

	node := h.peers.Node()
	data := SettingsPageData{
		CurrentUser:    currUser,
		Permissions:    perms,
		NodeID:         node.ID,
		NodeName:       node.Name,
		NodeVersion:    node.Version,
		NodePublicKey:  node.PublicKey(),
		SchemaVersion:  ledger.SchemaVersion,
		Ports:          h.peers.Ports(),
		ActiveNav:      "settings",
		ViewAsBanner:   viewBanner(r),
		Uloge:          ulogecvora.Trenutne(h.peers),
		Postavke:       h.postavkeCvora.za(r, "/settings"),
		SuccessMessage: r.URL.Query().Get("success"),
		ErrorMessage:   r.URL.Query().Get("error"),
		Izvana:         klijentIz(r).Izvana(),
	}

	if list, err := h.peers.ListPeers(ctx); err == nil {
		data.Peers = list
	} else {
		data.ErrorMessage = err.Error()
	}
	data.Self, _ = h.peers.SelfPeer(ctx)
	data.Network = h.peers.NetworkInfo()
	data.RokClanstva, data.RokOvlasti = h.peers.VlastitiRokovi(ctx)
	data.KopijaKljuca = mjesnoVrijeme(h.peers.KopijaKljucaKad(ctx))
	data.Members, data.ClanoviNecitljivi = h.clanoviZaPostavke(ctx)
	data.Opozivi = h.opoziviZaPostavke(ctx)

	if err := h.tmpl.ExecuteTemplate(w, "settings.html", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// clanoviZaPostavke je popis članova mreže za stranicu. Kad se ne da
// pročitati, greška ide u dnevnik programa, a stranica to kaže (necitljivi).
func (h *SettingsHandler) clanoviZaPostavke(ctx context.Context) (clanovi []peers.Member, necitljivi bool) {
	clanovi, err := h.peers.ListMembers(ctx)
	if err != nil {
		log.Printf("postavke: popis članova mreže se ne da pročitati: %v", err)
		return nil, true
	}
	razmjenarijecima.Clanovi(clanovi)
	return clanovi, false
}

// opozivNaStranici je što uz računalo na popisu članova piše o opozivima koje
// administrator ovdje još nije potvrdio, i njihove oznake. Gumb Obnovi šalje te
// oznake, pa potvrđuje samo ono što je na stranici pisalo.
type opozivNaStranici struct{ Recenice, Oznake []string }

// opoziviZaPostavke su ti opozivi po ključu računala. Kad se ne daju pročitati,
// greška ide u dnevnik programa, a gumb Obnovi tada ništa ne potvrđuje.
func (h *SettingsHandler) opoziviZaPostavke(ctx context.Context) map[string]opozivNaStranici {
	svi, err := h.peers.NepotvrdjeniOpozivi(ctx)
	if err != nil {
		log.Printf("postavke: opozivi članstva se ne daju pročitati: %v", err)
	}
	out := map[string]opozivNaStranici{}
	for kljuc, opozivi := range svi {
		out[kljuc] = opozivNaStranici{razmjenarijecima.Opozivi(opozivi), peers.OznakeOpoziva(opozivi)}
	}
	return out
}

// --- uparivanje ---

// HandlePairStatus javlja stanje uparivanja; nosi adresu računala koje se
// uparuje i kod, pa ga dobiva samo administrator
func (h *SettingsHandler) HandlePairStatus(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	writeJSON(w, stanjeUparivanja(r, h.peers.PairStatus()))
}

func (h *SettingsHandler) HandlePairListen(w http.ResponseWriter, r *http.Request) {
	if err := requireAdminSvojimOcima(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if err := h.peers.StartListening(); err != nil {
		http.Error(w, razmjenarijecima.Greska(err), http.StatusBadRequest)
		return
	}
	writeJSON(w, stanjeUparivanja(r, h.peers.PairStatus()))
}

func (h *SettingsHandler) HandlePairStop(w http.ResponseWriter, r *http.Request) {
	if err := requireAdminSvojimOcima(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	h.peers.StopListening()
	writeJSON(w, stanjeUparivanja(r, h.peers.PairStatus()))
}

func (h *SettingsHandler) HandlePairDial(w http.ResponseWriter, r *http.Request) {
	if err := requireAdminSvojimOcima(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	var req struct {
		Addr string `json:"addr"`
	}
	if err := decodeBody(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Addr) == "" {
		http.Error(w, "Adresa računala je obavezna", http.StatusBadRequest)
		return
	}
	if err := h.peers.DialPair(r.Context(), strings.TrimSpace(req.Addr)); err != nil {
		http.Error(w, porukaPoziva(r, err), http.StatusBadRequest)
		return
	}
	writeJSON(w, stanjeUparivanja(r, h.peers.PairStatus()))
}

// HandlePairConfirm je odluka o kodu uparivanja. Potvrda upisuje poznati
// čvor i njegove adrese, na računalu koje prima u mrežu prima i drugo
// računalo, a na računalu izvan mreže ovo ulazi u tuđu, pa izvana uvijek
// traži lozinku računa. Uz potvrdu ide kod koji je na stranici pisao kad je
// čovjek potvrdio (sas). Odbijanje ne traži ni lozinku ni kod.
func (h *SettingsHandler) HandlePairConfirm(w http.ResponseWriter, r *http.Request) {
	if err := requireAdminSvojimOcima(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	var req struct {
		Approved      bool   `json:"approved"`
		SAS           string `json:"sas"`
		LozinkaRacuna string `json:"lozinka_racuna"`
	}
	if err := decodeBody(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if req.Approved && !h.uzLozinkuIzvana(w, r, req.LozinkaRacuna) {
		return
	}
	outcome, err := h.peers.ConfirmPair(r.Context(), req.SAS, req.Approved, true) // administrator svojim očima, gore
	if err != nil {
		http.Error(w, razmjenarijecima.Greska(err), http.StatusBadRequest)
		return
	}
	if outcome.Primljen {
		zapisiClanstvo(r, prijavljeni(r), "primio je u mrežu računalo %q uparivanjem", outcome.Racunalo)
	}
	writeJSON(w, odgovorPotvrde(outcome))
}

// --- mreža i članstvo ---

// HandleCreateNetwork osniva mrežu: ovaj čvor dobiva ključ mreže. Izvana
// uz lozinku računa.
func (h *SettingsHandler) HandleCreateNetwork(w http.ResponseWriter, r *http.Request) {
	if err := requireAdminSvojimOcima(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	var req struct {
		Name          string `json:"name"`
		LozinkaRacuna string `json:"lozinka_racuna"`
	}
	if err := decodeBody(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !h.uzLozinkuIzvana(w, r, req.LozinkaRacuna) {
		return
	}
	if err := h.peers.CreateNetwork(r.Context(), strings.TrimSpace(req.Name)); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"success": true, "network": h.peers.NetworkInfo()})
}

func (h *SettingsHandler) HandleMembers(w http.ResponseWriter, r *http.Request) {
	members, err := h.peers.ListMembers(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if members == nil {
		members = []peers.Member{}
	}
	razmjenarijecima.Clanovi(members)
	writeJSON(w, map[string]any{"success": true, "network": h.peers.NetworkInfo(), "members": members})
}

// uzLozinkuIzvana pušta zahtjev s ovog računala i iz lokalne mreže, a
// izvana samo uz točnu lozinku računa prijavljene osobe. Kad vrati false,
// odgovor 403 je napisan, a odbijeni zahtjev upisan u dnevnik programa.
func (h *SettingsHandler) uzLozinkuIzvana(w http.ResponseWriter, r *http.Request, lozinka string) bool {
	if err := lozinkaIzvana(r, h.lozinkaRacuna, prijavljeni(r), lozinka); err != nil {
		odbijBezLozinke(w, r, prijavljeni(r), err)
		return false
	}
	return true
}

// smijeClanstvo pušta promjenu članstva i poznatih čvorova samo
// administratoru svojim očima, a izvana i uz lozinku računa iz tijela
// zahtjeva. Kad vrati false, odgovor je
// već napisan.
func (h *SettingsHandler) smijeClanstvo(w http.ResponseWriter, r *http.Request) bool {
	_, ok := h.zahtjevClanstva(w, r)
	return ok
}

// tijeloClanstva je tijelo zahtjeva za promjenu članstva: lozinka računa i, uz
// gumb Obnovi, oznake opoziva koje je stranica pokazala uz to računalo
type tijeloClanstva struct {
	LozinkaRacuna string   `json:"lozinka_racuna"`
	Opozivi       []string `json:"opozivi"`
}

// zahtjevClanstva je smijeClanstvo koji vrati i tijelo zahtjeva
func (h *SettingsHandler) zahtjevClanstva(w http.ResponseWriter, r *http.Request) (req tijeloClanstva, ok bool) {
	if err := requireAdminSvojimOcima(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return req, false
	}
	if err := decodeBody(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return req, false
	}
	return req, h.uzLozinkuIzvana(w, r, req.LozinkaRacuna)
}

func (h *SettingsHandler) HandleRevokeMember(w http.ResponseWriter, r *http.Request) {
	if !h.smijeClanstvo(w, r) {
		return
	}
	cvor := r.PathValue("node")
	pogodjeni, err := h.peers.RevokeMembership(r.Context(), cvor)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	zapisiClanstvo(r, prijavljeni(r), "opozvao je članstvo računala %q", cvor)
	writeJSON(w, map[string]any{"success": true, "pogodjeni": pogodjeni})
}

// --- pronalaženje i sinkronizacija ---

// HandleIzdajOvlast daje članu ovlast da prima druge (samo nositelj ključa mreže)
func (h *SettingsHandler) HandleIzdajOvlast(w http.ResponseWriter, r *http.Request) {
	if !h.smijeClanstvo(w, r) {
		return
	}
	cvor := r.PathValue("node")
	o, err := h.peers.IzdajOvlast(r.Context(), cvor)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	zapisiClanstvo(r, prijavljeni(r), "dao je ovlast za primanje računalu %q", cvor)
	writeJSON(w, map[string]any{"success": true, "ovlast": o})
}

// HandleOpozoviOvlast oduzima ovlast za primanje; vraća čvorove koje je
// primatelj primio (njihova članstva time ne vrijede)
func (h *SettingsHandler) HandleOpozoviOvlast(w http.ResponseWriter, r *http.Request) {
	if !h.smijeClanstvo(w, r) {
		return
	}
	cvor := r.PathValue("node")
	pogodjeni, err := h.peers.OpozoviOvlast(r.Context(), cvor)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	zapisiClanstvo(r, prijavljeni(r), "oduzeo je ovlast za primanje računalu %q", cvor)
	writeJSON(w, map[string]any{"success": true, "pogodjeni": pogodjeni})
}

// najveciZahtjevPrimanja ograđuje tijelo zahtjeva s datotekom zahtjeva
const najveciZahtjevPrimanja = 256 << 10

// HandleProcitajZahtjev provjerava oblik i potpis zahtjeva novog računala i
// vraća tko traži primanje; ništa ne upisuje
func (h *SettingsHandler) HandleProcitajZahtjev(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	var req struct {
		Zahtjev string `json:"zahtjev"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, najveciZahtjevPrimanja)
	if err := decodeBody(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	z, err := h.peers.ProcitajZahtjev([]byte(req.Zahtjev))
	if err != nil {
		http.Error(w, razmjenarijecima.Greska(err), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"success": true, "cvor": z.Cvor, "naziv": z.Naziv, "izdanje": z.Izdanje,
		"vrijeme": z.Vrijeme})
}

// HandlePrimiZahtjev prima računalo iz zahtjeva kad kod za primanje (koji je
// čovjek s tog računala pročitao telefonom) odgovara zahtjevu, i vraća
// potvrdu za datoteku; uz ovlast samo kod nositelja ključa mreže. Izvana
// traži i lozinku računa.
func (h *SettingsHandler) HandlePrimiZahtjev(w http.ResponseWriter, r *http.Request) {
	if err := requireAdminSvojimOcima(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	var req struct {
		Zahtjev       string `json:"zahtjev"`
		Kod           string `json:"kod"`
		Ovlast        bool   `json:"ovlast"`
		LozinkaRacuna string `json:"lozinka_racuna"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, najveciZahtjevPrimanja)
	if err := decodeBody(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	z, err := h.peers.ProcitajZahtjev([]byte(req.Zahtjev))
	if err != nil {
		http.Error(w, razmjenarijecima.Greska(err), http.StatusBadRequest)
		return
	}
	if err := lozinkaIzvana(r, h.lozinkaRacuna, prijavljeni(r), req.LozinkaRacuna); err != nil {
		odbijBezLozinke(w, r, prijavljeni(r), err)
		return
	}
	potvrda, err := h.peers.PrimiZahtjev(r.Context(), []byte(req.Zahtjev), req.Kod, req.Ovlast)
	if err != nil {
		http.Error(w, razmjenarijecima.Greska(err), http.StatusBadRequest)
		return
	}
	zapisiClanstvo(r, prijavljeni(r), opisPrimanja(req.Ovlast), z.Cvor)
	writeJSON(w, map[string]any{"success": true, "potvrda": string(potvrda),
		"datoteka": "gocop-potvrda-" + z.Cvor + ".json"})
}

// opisPrimanja je radnja za dnevnik programa pri primanju na daljinu
func opisPrimanja(ovlast bool) string {
	if ovlast {
		return "primio je u mrežu na daljinu računalo %q i dao mu ovlast za primanje"
	}
	return "primio je u mrežu na daljinu računalo %q"
}

func (h *SettingsHandler) HandleSyncNow(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	nodeID := r.PathValue("node")
	ctx, cancel := kontekstRazmjene(r)
	defer cancel()

	if nodeID == "" || nodeID == "all" {
		writeJSON(w, map[string]any{"success": true, "results": rezultatiRazmjene(r, razmjenarijecima.IshodiRazmjene(h.peers.SyncAll(ctx)))})
		return
	}
	applied, sent, err := h.peers.SyncWith(ctx, nodeID)
	if err != nil && greskaIzBaze(err) {
		log.Printf("sinkronizacija s %s: %v", nodeID, err)
		http.Error(w, razmjenaZbogBaze, http.StatusInternalServerError)
		return
	}
	if err != nil {
		http.Error(w, porukaVeze(r, err, opcaPorukaRazmjene), http.StatusBadGateway)
		return
	}
	writeJSON(w, map[string]any{"success": true, "applied": applied, "sent": sent})
}

// HandleForgetPeer zaboravlja čvor; izvana uz lozinku računa
func (h *SettingsHandler) HandleForgetPeer(w http.ResponseWriter, r *http.Request) {
	if !h.smijeClanstvo(w, r) {
		return
	}
	if err := h.peers.ForgetPeer(r.Context(), r.PathValue("node")); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"success": true})
}

// HandlePublicAddress dodaje ili miče javnu adresu čvora (domenski čvor);
// za ovaj čvor time ured objavljuje gdje ga se nalazi. Izvana uz lozinku
// računa.
func (h *SettingsHandler) HandlePublicAddress(w http.ResponseWriter, r *http.Request) {
	if err := requireAdminSvojimOcima(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	var req struct {
		Add           string `json:"add"`
		Remove        string `json:"remove"`
		LozinkaRacuna string `json:"lozinka_racuna"`
	}
	if err := decodeBody(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !h.uzLozinkuIzvana(w, r, req.LozinkaRacuna) {
		return
	}
	p, err := h.peers.PublicAddress(r.Context(), r.PathValue("node"), req.Add, req.Remove)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"success": true, "peer": p})
}

// HandleUloge sprema uloge ovog čvora: preuzima li vodostaje s izvora i
// izdaje li prognozu. Vrijede od sljedećeg satnog kruga.
func (h *SettingsHandler) HandleUloge(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		redirectWith(w, r, "/settings", "error", "Neispravan zahtjev")
		return
	}
	u := ulogecvora.Uloge{Preuzima: r.FormValue("preuzima") == "1", Izdaje: r.FormValue("izdaje") == "1"}
	if err := ulogecvora.Postavi(r.Context(), h.peers, u); err != nil {
		redirectWith(w, r, "/settings", "error", err.Error())
		return
	}
	poruka := "Uloge su spremljene i vrijede od sljedećeg satnog kruga."
	if !u.Izdaje {
		poruka += " Prognoza stiže razmjenom od računala koje je izdaje."
	}
	redirectWith(w, r, "/settings", "success", poruka)
}

// HandleSetBootstrap označava čvor kao stalno izložen (domena) ili to skida.
// Adrese se ovdje ne mijenjaju, nego samo kroz HandlePublicAddress, koji
// provjerava njihov oblik. Izvana uz lozinku računa.
func (h *SettingsHandler) HandleSetBootstrap(w http.ResponseWriter, r *http.Request) {
	if err := requireAdminSvojimOcima(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	var req struct {
		Bootstrap     bool   `json:"bootstrap"`
		LozinkaRacuna string `json:"lozinka_racuna"`
	}
	if err := decodeBody(r, &req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if !h.uzLozinkuIzvana(w, r, req.LozinkaRacuna) {
		return
	}
	nepoznat := false
	_, err := h.peers.IzmijeniCvor(r.Context(), r.PathValue("node"), func(p *peers.Peer) (*peers.Peer, error) {
		if p == nil {
			nepoznat = true
			return nil, nil
		}
		p.IsBootstrap = req.Bootstrap
		return p, nil
	})
	if nepoznat {
		http.Error(w, "računalo nije poznato", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"success": true})
}

// --- povijest zapisa ---

// HandleHistory vraća verzije jednog zapisa iz knjige, od najnovije. Zapis
// čvora nosi adrese, pa povijest vidi samo administrator.
func (h *SettingsHandler) HandleHistory(w http.ResponseWriter, r *http.Request) {
	if err := requireAdmin(r); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	entity, id := r.PathValue("entity"), r.PathValue("id")
	history, err := h.rec.History(r.Context(), entity, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if history == nil {
		history = []ledger.Version{}
	}
	writeJSON(w, map[string]any{"success": true, "entity": entity, "id": id, "versions": history})
}

// --- pomoćne ---

func requireAdmin(r *http.Request) error {
	perms, _ := r.Context().Value(contextKeyPerms).(*models.UserPermissions)
	if perms == nil || !perms.IsGlobalAdmin {
		return errForbidden
	}
	return nil
}

var errForbidden = &forbiddenError{}

type forbiddenError struct{}

func (*forbiddenError) Error() string {
	return "ovu radnju smije obaviti samo globalni administrator"
}

// jsonTijelo javlja nosi li zahtjev JSON. Vrsta se čita točno: tuđa stranica
// smije bez pitanja poslati samo text/plain, obrazac ili multipart, pa
// "text/plain; x=application/json" ne smije proći kao JSON.
func jsonTijelo(r *http.Request) bool {
	vrsta, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && vrsta == "application/json"
}

func decodeBody(r *http.Request, v any) error {
	if jsonTijelo(r) {
		if err := json.NewDecoder(r.Body).Decode(v); err != nil {
			return errBadJSON(err)
		}
		return nil
	}
	return r.ParseForm()
}

func contextWithTimeout(r *http.Request, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), d)
}
