package web

import (
	"cmp"
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"gocop/internal/models"
	"gocop/internal/plato"
	"gocop/internal/prognoza"
	"gocop/internal/repository"
)

// Ručna oznaka kvara mjernog uređaja na stranici letve (Odluke (18. 12.
// 2026.)): gumb „Označi kvar uređaja”, okvir „Mjerni uređaj je u kvaru od …
// Označio … Prognoza ne uzima njegova očitanja.” s gumbima „Uređaj opet
// radi” i „Oznaka je pogrešna” (briše oznaku). Ispod je popis svih oznaka
// letve, i zatvorenih, svaka s gumbom „Oznaka je pogrešna”. Stavlja, zatvara
// i briše tko smije uređivati letvu ili ručno pokrenuti prognozu, a gumb je
// na letvama kojima se očitanja preuzimaju i na onima koje prognoza čita
// (kvarSeOznacava). Na letvi koju prognoza ne čita rečenice ne govore o
// prognozi nego o programu (tkoUzima).
// Obrazac ima i neobavezno polje „Do kada”: uz njega oznaka nastaje
// zatvorena, za kvar koji je već prošao. Dok uređaj ima otvorenu oznaku,
// obrazac „Označi i raniji kvar koji je već prošao” prima samo takvu oznaku,
// s krajem prije početka otvorene.

// OznakaKvara je okvir ručne oznake kvara na stranici letve.
type OznakaKvara struct {
	ID      string
	Od      string // npr. „15. 12. u 15 h”
	Oznacio string
	Razlog  string
	Mijenja bool // uređaj se pod oznakom opet mijenja
	// Otvorenih je koliko letva ima otvorenih oznaka: dvije nastanu kad je
	// označe dva računala bez veze, a gumb „Oznaka je pogrešna” u okviru
	// briše sve.
	Otvorenih int
	// PokrivaDruga: zatvorena oznaka letve pokriva dio vremena neke od
	// otvorenih oznaka, pa prognoza ta očitanja ne uzima ni nakon brisanja
	PokrivaDruga bool
}

// ObrazacKvara je obrazac „Označi kvar uređaja”; Od je prijedlog za polje
// „Od kada” (datetime-local, po našem vremenu). Polje „Do kada” je prazno.
// Uz otvorenu oznaku obrazac je samo za kvar koji je već prošao: PrijeOtvorene
// je tada početak otvorene oznake („22. 12. u 12 h”), „Do kada” je obavezan,
// a Najkasnije je najkasniji sat koji oba polja primaju.
type ObrazacKvara struct{ Od, PrijeOtvorene, Najkasnije string }

// RedakOznake je jedna ručna oznaka kvara u popisu na stranici letve; Do je
// prazno dok oznaka traje.
type RedakOznake struct {
	ID, Od, Do        string
	Oznacio, Zatvorio string
	Razlog            string
	// DrugaOtvorena: oznaka je otvorena, a letva ima još jednu otvorenu, pa
	// uređaj ostaje označen i kad se ova obriše
	DrugaOtvorena bool
	// PokrivaDruga: druga oznaka letve pokriva dio vremena ove oznake (bilo
	// otvorene ili zatvorene), pa prognoza ta očitanja ne uzima ni kad se ova
	// obriše
	PokrivaDruga bool
	// Samo: oznaka je zatvorena u satu u kojem počinje, pa redak kaže samo
	// taj sat („Samo 18. 12. u 21 h.”, Odluke (18. 12. 2026.))
	Samo bool
}

// kvarSeOznacava javlja nudi li se na letvi oznaka kvara uređaja: kad se
// njezina očitanja preuzimaju ili kad je prognoza čita (elektranu, kojoj
// operater šalje podatke mimo preuzimanja). Oznaka se vodi po šifri letve.
func kvarSeOznacava(st *models.Station) bool {
	return st.Code != "" && (st.CitaSeSUredjaja() || prognoza.LetvaUlaziUPrognozu(st.Code))
}

// tkoUzima je tko uzima očitanja uređaja letve, za rečenice o oznaci kvara:
// „Prognoza” na letvi koju ona čita, inače „Program” (stadij obrane, graf i
// arhiva).
func tkoUzima(letva string) string {
	if prognoza.LetvaUlaziUPrognozu(letva) {
		return "Prognoza"
	}
	return "Program"
}

// SetOznakeKvara daje rukovatelju ručne oznake kvara i pravo da ih se
// stavlja; bez njih stranica letve gumba nema.
func (h *ReadingsHandler) SetOznakeKvara(repo func() *repository.KvarUredjajaRepository, smije func(*models.UserPermissions, string) (bool, error)) {
	h.oznakeKvara, h.smijeOznacitiKvar = repo, smije
}

// repoOznaka je repozitorij ručnih oznaka kvara; nil bez baze.
func (h *ReadingsHandler) repoOznaka() *repository.KvarUredjajaRepository {
	if h.oznakeKvara == nil {
		return nil
	}
	return h.oznakeKvara()
}

// pravoNaOznaku javlja smije li osoba stavljati, zatvarati i brisati oznaku
// kvara uređaja letve; bez baze oznaka nema.
func (h *ReadingsHandler) pravoNaOznaku(perms *models.UserPermissions, st *models.Station) (bool, error) {
	if st == nil || h.repoOznaka() == nil || h.smijeOznacitiKvar == nil {
		return false, nil
	}
	return h.smijeOznacitiKvar(perms, st.Code)
}

// oznakaNaStranici puni okvir ručne oznake i popis svih oznaka letve, a
// obrazac kad uređaj nije označen, ili uz oznaku samo za kvar koji je već
// prošao; k je kvar koji traje na letvi (nil kad ga nema), a ceka čekanje
// ručnog očitanja letve.
func (h *ReadingsHandler) oznakaNaStranici(ctx context.Context, data *ReadingHistoryData, st *models.Station, k *plato.Kvar,
	ceka models.CekanjeRucnog, sada time.Time) {
	smije := h.provjeriOznakuNaStranici(data, st)
	data.SmijeMaknutiKvar = smije
	oznake, procitane := h.procitaneOznake(ctx, st)
	data.OznakeKvara = popisOznaka(oznake, sada)
	data.IzdvojeniSati = h.izdvojeniSati(ctx, st, oznake, procitane, ceka, sada)
	if k != nil && k.Oznaka != nil {
		o := k.Oznaka
		data.OznakaKvara = &OznakaKvara{ID: o.ID, Od: satOznake(o.Od), Oznacio: o.Oznacio, Razlog: o.Razlog, Mijenja: o.Mijenja,
			Otvorenih: max(otvorenih(oznake), 1), PokrivaDruga: otvorenePokrivaZatvorena(oznake, sada)}
	}
	data.TkoUzima = tkoUzima(st.Code)
	if smije && kvarSeOznacava(st) {
		data.ObrazacKvara = obrazacKvara(k, data.Latest, oznake, sada)
	}
}

// provjeriOznakuNaStranici provjerava pravo na oznaku kvara za prikaz stranice:
// grešku čitanja zapisuje u dnevnik programa i javlja korisniku, a stranica se
// i dalje prikaže.
func (h *ReadingsHandler) provjeriOznakuNaStranici(data *ReadingHistoryData, st *models.Station) bool {
	smije, err := h.pravoNaOznaku(data.Permissions, st)
	if err != nil {
		log.Printf("oznake kvara letve %s: provjera prava: %v", st.Code, err)
		data.ErrorMessage = cmp.Or(data.ErrorMessage,
			"Prava za oznaku kvara na ovoj letvi trenutačno se ne daju provjeriti. Pokušaj ponovno.")
		return false
	}
	return smije
}

// obrazacKvara je obrazac „Označi kvar uređaja”, a dok letva ima otvorenu
// oznaku obrazac samo za kvar koji je već prošao.
func obrazacKvara(k *plato.Kvar, zadnje *models.Reading, oznake []models.KvarUredjaja, sada time.Time) *ObrazacKvara {
	if o := prvaOtvorena(oznake); o != nil {
		return obrazacProslog(o.Od)
	}
	return &ObrazacKvara{Od: prijedlogPocetka(k, zadnje, sada, krajZadnje(oznake))}
}

// obrazacProslog je obrazac za kvar koji je već prošao, uz otvorenu oznaku
// od pocetak: kraj mora biti prije sata u kojem ona počinje, jer taj sat
// pripada njoj. Prijedlog početka je zadnji takav sat.
func obrazacProslog(pocetak time.Time) *ObrazacKvara {
	zadnji := pocetak.Truncate(time.Hour).Add(-time.Hour).In(models.Zagreb).Format(oblikSata)
	return &ObrazacKvara{Od: zadnji, PrijeOtvorene: satOznake(pocetak), Najkasnije: zadnji}
}

// oznakeLetve su ručne oznake kvara letve, najnovija prva; prazno bez baze
// ili kad se ne daju pročitati.
func (h *ReadingsHandler) oznakeLetve(ctx context.Context, st *models.Station) []models.KvarUredjaja {
	oznake, _ := h.procitaneOznake(ctx, st)
	return oznake
}

// procitaneOznake su ručne oznake kvara letve i jesu li pročitane: bez
// spremišta oznaka ili kad čitanje padne nisu.
func (h *ReadingsHandler) procitaneOznake(ctx context.Context, st *models.Station) ([]models.KvarUredjaja, bool) {
	repo := h.repoOznaka()
	if repo == nil {
		return nil, false
	}
	oznake, err := repo.ZaLetvu(ctx, st.Code)
	if err != nil {
		log.Printf("oznake kvara letve %s: %v", st.Code, err)
		return nil, false
	}
	return oznake, true
}

// krajZadnje je najkasniji kraj zatvorenih oznaka; nula kad ih nema.
func krajZadnje(oznake []models.KvarUredjaja) time.Time {
	var kraj time.Time
	for _, o := range oznake {
		if o.Do != nil && o.Do.After(kraj) {
			kraj = *o.Do
		}
	}
	return kraj
}

// otvorenih je broj otvorenih oznaka.
func otvorenih(oznake []models.KvarUredjaja) int {
	n := 0
	for _, o := range oznake {
		if o.Aktivan() {
			n++
		}
	}
	return n
}

// popisOznaka su retci popisa oznaka na stranici letve: sve oznake letve, i
// stare, jer ni prognoza ni krajnosti i profil letve ne uzimaju sate ni
// jedne od njih, pa svaka mora imati gumb za brisanje. Potvrda brisanja
// kaže ostaje li uređaj označen (DrugaOtvorena) ili vrijeme oznake pokriva
// druga (PokrivaDruga).
func popisOznaka(oznake []models.KvarUredjaja, sada time.Time) []RedakOznake {
	otvorene := otvorenih(oznake)
	out := make([]RedakOznake, 0, len(oznake))
	for i, o := range oznake {
		r := RedakOznake{ID: o.ID, Od: satOznake(o.Od), Oznacio: o.Oznacio, Zatvorio: o.Zatvorio, Razlog: o.Razlog,
			DrugaOtvorena: o.Aktivan() && otvorene > 1,
			PokrivaDruga:  pokrivaJos(o, slices.Concat(oznake[:i], oznake[i+1:]), sada)}
		r.zatvorena(o)
		out = append(out, r)
	}
	return out
}

// zatvorena upisuje u redak kraj zatvorene oznake i kaže je li zatvorena u
// satu u kojem počinje.
func (r *RedakOznake) zatvorena(o models.KvarUredjaja) {
	if o.Aktivan() {
		return
	}
	r.Do = satOznake(*o.Do)
	r.Samo = o.Od.Truncate(time.Hour).Equal(o.Do.Truncate(time.Hour))
}

// prijedlogPocetka je početak kvara koji obrazac nudi: početak prepoznatog
// kvara koji traje, inače zadnje očitanje (ono kojemu se još vjeruje), inače
// sada; na puni sat. Nikad nije prije najranijeg početka koji obrazac prima
// (najraniji, iza zatvorene oznake koja završava u poslije), ni poslije sada.
func prijedlogPocetka(k *plato.Kvar, zadnje *models.Reading, sada, poslije time.Time) string {
	t := sada
	switch {
	case k != nil && k.Traje:
		t = k.Od
	case zadnje != nil:
		t = zadnje.MeasuredAt
	}
	t = t.Truncate(time.Hour)
	if n := najraniji(poslije, sada); t.Before(n) {
		t = n
	}
	if t.After(sada) {
		t = sada.Truncate(time.Hour)
	}
	return t.In(models.Zagreb).Format("2006-01-02T15:04")
}

// satOznake je trenutak oznake po našem vremenu, npr. „15. 12. u 15 h”.
func satOznake(t time.Time) string {
	z := t.In(models.Zagreb)
	return z.Format("2. 1.") + " u " + strconv.Itoa(z.Hour()) + " h"
}

// letvaOznake je letva iz adrese i stranica na koju se vraća; ok je false
// kad letve nema, osoba nema pravo ili se (oznaci: stavlja novu oznaku) kvar
// na letvi ne označava (kvarSeOznacava), a odgovor je tada već poslan.
func (h *ReadingsHandler) letvaOznake(w http.ResponseWriter, r *http.Request, oznaci bool) (*models.Station, string, bool) {
	st, ok := h.ucitajPostaju(w, r, r.PathValue("id"))
	if !ok {
		return nil, "", false
	}
	back := "/readings/station/" + st.ID.String()
	_, perms := h.base(r)
	smije, err := h.pravoNaOznaku(perms, st)
	switch {
	case err != nil:
		log.Printf("oznake kvara letve %s: provjera prava: %v", st.Code, err)
		redirectWith(w, r, back, "error", "Prava za letvu "+st.Name+" trenutačno se ne daju provjeriti. Pokušaj ponovno.")
		return nil, "", false
	case !smije:
		redirectWith(w, r, back, "error", "Nemaš pravo označavati kvar mjernog uređaja na letvi "+st.Name+".")
		return nil, "", false
	case oznaci && !kvarSeOznacava(st):
		redirectWith(w, r, back, "error", "Kvar nije označen: očitanja letve "+st.Name+" ne preuzimaju se s mjernog uređaja.")
		return nil, "", false
	}
	return st, back, true
}

// OznaciKvarUredjaja stavlja ručnu oznaku kvara na mjerni uređaj letve.
func (h *ReadingsHandler) OznaciKvarUredjaja(w http.ResponseWriter, r *http.Request) {
	st, back, ok := h.letvaOznake(w, r, true)
	if !ok {
		return
	}
	sada := time.Now()
	k, poruka := h.oznakaIzObrasca(r, st, sada)
	if poruka != "" {
		redirectWith(w, r, back, "error", poruka)
		return
	}
	if err := h.repoOznaka().Oznaci(r.Context(), &k, sada); err != nil {
		redirectWith(w, r, back, "error", "Kvar nije označen: "+porukaOznakeKvara(err))
		return
	}
	h.zaboraviStanje(st.Code)
	h.uskladiPragObrane(r.Context(), st)
	redirectWith(w, r, back, "success", porukaNoveOznake(k))
}

// oblikSata je oblik polja datetime-local u obrascu oznake.
const oblikSata = "2006-01-02T15:04"

// oznakaIzObrasca slaže oznaku iz obrasca „Označi kvar uređaja”, na puni
// sat (sat koji postoji dvaput: ranijiIKasniji); uz grešku vraća poruku što
// ne valja i što upisati.
func (h *ReadingsHandler) oznakaIzObrasca(r *http.Request, st *models.Station, sada time.Time) (models.KvarUredjaja, string) {
	k := models.KvarUredjaja{Letva: st.Code, Razlog: r.PostFormValue("razlog")}
	od, err := time.ParseInLocation(oblikSata, r.PostFormValue("od"), models.Zagreb)
	if err != nil {
		return k, "Kvar nije označen: " + models.ErrPocetakKvara.Error() + "."
	}
	oba := ranijiIKasniji(od)
	k.Od = oba[0].Truncate(time.Hour)
	do, poruka := krajIzObrasca(r.PostFormValue("do"), k.Od, sada)
	if poruka != "" {
		return k, poruka
	}
	k.Do = do
	if poruka := pocetakBezPreklapanja(&k, oba[1], h.oznakeLetve(r.Context(), st), sada); poruka != "" {
		return k, poruka
	}
	if u, _ := h.base(r); u != nil {
		k.Oznacio, k.OznacioID = u.FullName, u.ID.String()
	}
	return k, ""
}

// krajIzObrasca je kraj kvara iz polja „Do kada”, na puni sat: nil kad je
// polje prazno (kvar još traje). Od sata koji postoji dvaput uzima kasniji
// (ranijiIKasniji), osim dok on još nije počeo. Kraj ne smije biti u budućnosti
// ni prije početka od; tada vraća poruku što ne valja i što upisati.
func krajIzObrasca(polje string, od, sada time.Time) (*time.Time, string) {
	if strings.TrimSpace(polje) == "" {
		return nil, ""
	}
	do, err := time.ParseInLocation(oblikSata, polje, models.Zagreb)
	oba := ranijiIKasniji(do)
	if do = oba[1].Truncate(time.Hour); do.After(sada) {
		do = oba[0].Truncate(time.Hour)
	}
	switch {
	case err != nil:
		return nil, "Kvar nije označen: „Do kada” se ne da pročitati. Upiši datum i sat, ili ostavi polje prazno ako kvar još traje."
	case do.After(sada):
		return nil, "Kvar nije označen: „Do kada” je u budućnosti. Upiši sat do sada, ili ostavi polje prazno ako kvar još traje."
	case do.Before(od):
		return nil, "Kvar nije označen: „Do kada” (" + satOznake(do) + ") je prije „Od kada” (" + satOznake(od) +
			"). Upiši kraj koji nije prije početka."
	}
	return &do, ""
}

// ranijiIKasniji su raniji i kasniji trenutak s istim satom na zidu kao t:
// u noći prijelaza na zimsko vrijeme sat između 2 i 3 postoji dvaput, pa
// oznaka počinje u ranijem i završava u kasnijem, da pokrije cijelo
// razdoblje na koje osoba misli. Za svako drugo vrijeme oba su t.
func ranijiIKasniji(t time.Time) [2]time.Time {
	zid, out := t.In(models.Zagreb).Format(oblikSata), [2]time.Time{t, t}
	if p := t.Add(-time.Hour); p.In(models.Zagreb).Format(oblikSata) == zid {
		out[0] = p
	}
	if n := t.Add(time.Hour); n.In(models.Zagreb).Format(oblikSata) == zid {
		out[1] = n
	}
	return out
}

// pocetakBezPreklapanja je poruka kad se nova oznaka k preklapa s oznakama
// letve (preklapanjeNove). Kad je upisani početak postojao dvaput, a raniji
// od dva pada u postojeću oznaku, a kasniji ne, k počinje u kasnijem: tako
// ni prijedlog početka iza zatvorene oznake ne bude odbijen.
func pocetakBezPreklapanja(k *models.KvarUredjaja, kasniji time.Time, oznake []models.KvarUredjaja, sada time.Time) string {
	poruka := preklapanjeNove(*k, oznake, sada)
	drugi := *k
	drugi.Od = kasniji.Truncate(time.Hour)
	if poruka == "" || drugi.Od.Equal(k.Od) || preklapanjeNove(drugi, oznake, sada) != "" {
		return poruka
	}
	k.Od = drugi.Od
	return ""
}

// preklapanjeNove je poruka kad se nova oznaka preklapa s nekom od oznaka
// letve; prazno inače. Otvorena oznaka ne smije uz drugu otvorenu i mora
// početi iza zadnje zatvorene (preklapanje). Zatvorena smije stati i između
// starih oznaka, ali ne smije dirati nijednu: sat u kojem je oznaka
// zatvorena pripada njoj.
func preklapanjeNove(k models.KvarUredjaja, oznake []models.KvarUredjaja, sada time.Time) string {
	if k.Aktivan() {
		return cmp.Or(uzOtvorenu(oznake), preklapanje(k.Od, oznake, sada))
	}
	for _, o := range oznake {
		if !o.Od.After(*k.Do) && !krajOznake(o, sada).Before(k.Od) {
			return "Kvar nije označen: uređaj je već označen kao pokvaren " + vrijemeOznake(o) + ". Upiši vrijeme koje se s tim ne preklapa."
		}
	}
	return ""
}

// uzOtvorenu je poruka kad letva već ima otvorenu oznaku, a nova bi bila
// druga otvorena: tada se smije označiti samo raniji kvar s „Do kada”.
// Prazno kad otvorene oznake nema.
func uzOtvorenu(oznake []models.KvarUredjaja) string {
	o := prvaOtvorena(oznake)
	if o == nil {
		return ""
	}
	return "Kvar nije označen: uređaj je već označen kao pokvaren " + vrijemeOznake(*o) +
		". Raniji kvar koji je već prošao označi s „Do kada”."
}

// vrijemeOznake je vrijeme oznake riječima, npr. „od 8. 12. u 5 h do 8. 12.
// u 9 h”, „samo 8. 12. u 5 h” ili „od 8. 12. u 5 h, a oznaka još traje”.
func vrijemeOznake(o models.KvarUredjaja) string {
	switch {
	case o.Aktivan():
		return "od " + satOznake(o.Od) + ", a oznaka još traje"
	case uJednomSatu(o):
		return "samo " + satOznake(o.Od)
	}
	return "od " + satOznake(o.Od) + " do " + satOznake(*o.Do)
}

// uJednomSatu javlja je li oznaka zatvorena u satu u kojem počinje.
func uJednomSatu(o models.KvarUredjaja) bool {
	return !o.Aktivan() && o.Od.Truncate(time.Hour).Equal(o.Do.Truncate(time.Hour))
}

// porukaNoveOznake je poruka uspjeha nakon spremljene oznake.
func porukaNoveOznake(k models.KvarUredjaja) string {
	neUzima := "Program za stadij obrane, graf i arhivu ne uzima "
	if prognoza.LetvaUlaziUPrognozu(k.Letva) {
		neUzima = "Prognoza od sljedećeg izdanja ne uzima "
	}
	switch {
	case k.Aktivan():
		return "Mjerni uređaj je označen kao pokvaren od " + satOznake(k.Od) + ". " + neUzima + "njegova očitanja."
	case uJednomSatu(k):
		return "Mjerni uređaj je označen kao pokvaren " + vrijemeOznake(k) + ". " + neUzima + "njegovo očitanje iz tog sata."
	}
	return "Mjerni uređaj je označen kao pokvaren " + vrijemeOznake(k) + ". " + neUzima + "njegova očitanja iz tog vremena."
}

// najraniji je najraniji početak nove oznake iza zatvorene oznake koja
// završava u kraj: prvi puni sat iza kraja, jer sat u kojem je zatvorena
// pripada njoj (i kad je zatvorena točno na sat, jer je kraj dio oznake).
// Kad je zatvorena u tekućem satu (ili joj je kraj zbog sata drugog
// računala u budućnosti), tekući sat: kvar se tada da označiti odmah nakon
// preranog „Uređaj opet radi”, a prognozi jedan zajednički sat ne smeta.
func najraniji(kraj, sada time.Time) time.Time {
	prvi, sat := kraj.Truncate(time.Hour).Add(time.Hour), sada.Truncate(time.Hour)
	if prvi.After(sat) {
		return sat
	}
	return prvi
}

// preklapanje je poruka kad nova oznaka počinje prije najranijeg početka iza
// zadnje zatvorene oznake letve; prazno inače (Odluke (18. 12. 2026.)). Sat
// u poruci je kraj kakav se vidi u popisu oznaka, pa „poslije toga” znači
// prvi sat koji program prima. Ništa se ne gubi: oznaka od tog sata pokrije
// isto vrijeme.
func preklapanje(od time.Time, oznake []models.KvarUredjaja, sada time.Time) string {
	kraj := krajZadnje(oznake)
	if !od.Before(najraniji(kraj, sada)) {
		return ""
	}
	return "Kvar nije označen: uređaj je već bio označen kao pokvaren do " + satOznake(kraj) + ". Upiši početak poslije toga."
}

// ZatvoriKvarUredjaja zatvara oznaku: uređaj opet radi od sada.
func (h *ReadingsHandler) ZatvoriKvarUredjaja(w http.ResponseWriter, r *http.Request) {
	st, _, back, ok := h.oznakaLetve(w, r)
	if !ok {
		return
	}
	var ime, id string
	if u, _ := h.base(r); u != nil {
		ime, id = u.FullName, u.ID.String()
	}
	n, err := h.repoOznaka().Zatvori(r.Context(), r.PathValue("kvar"), ime, id, time.Now())
	if err != nil {
		redirectWith(w, r, back, "error", "Oznaka nije zatvorena: "+porukaOznakeKvara(err))
		return
	}
	h.zaboraviStanje(st.Code)
	if n == 0 {
		redirectWith(w, r, back, "error", h.vecZatvorena(r.Context(), st, "zatvoreno", "Ako opet radi, klikni još jednom „Uređaj opet radi”."))
		return
	}
	h.uskladiPragObrane(r.Context(), st)
	if n > 1 {
		redirectWith(w, r, back, "success", "Sve otvorene oznake kvara ("+strconv.Itoa(n)+") su zatvorene. "+tkoUzima(st.Code)+" opet uzima očitanja uređaja od sada.")
		return
	}
	redirectWith(w, r, back, "success", "Oznaka kvara je zatvorena. "+tkoUzima(st.Code)+" opet uzima očitanja uređaja od sada.")
}

// ObrisiKvarUredjaja briše pogrešnu oznaku: gumb u popisu oznaka (samo=1)
// samo nju, a gumb u okviru uz otvorenu i sve druge otvorene oznake letve;
// prognoza opet uzima i očitanja iz vremena oznake. Okvir stoji samo uz
// otvorenu oznaku, pa gumb iz okvira nad zatvorenom ne briše ništa.
func (h *ReadingsHandler) ObrisiKvarUredjaja(w http.ResponseWriter, r *http.Request) {
	st, k, back, ok := h.oznakaLetve(w, r)
	if !ok {
		return
	}
	if !k.Aktivan() && r.FormValue("samo") != "1" {
		h.zaboraviStanje(st.Code)
		redirectWith(w, r, back, "error", h.vecZatvorena(r.Context(), st, "obrisano", "Ako nije bio u kvaru, klikni još jednom „Oznaka je pogrešna”."))
		return
	}
	poruka, err := h.obrisiOznaku(r, st)
	if err != nil {
		redirectWith(w, r, back, "error", "Oznaka nije obrisana: "+porukaOznakeKvara(err))
		return
	}
	h.zaboraviStanje(st.Code)
	h.uskladiPragObrane(r.Context(), st)
	redirectWith(w, r, back, "success", poruka)
}

// obrisiOznaku briše oznaku iz adrese i vraća poruku o tome: gumb u okviru
// briše i sve druge otvorene oznake letve, a gumb u popisu (samo=1) samo
// nju. Kad je obrisana otvorena oznaka, a druga otvorena ostaje, poruka kaže
// da je uređaj i dalje označen.
func (h *ReadingsHandler) obrisiOznaku(r *http.Request, st *models.Station) (string, error) {
	repo, id := h.repoOznaka(), r.PathValue("kvar")
	if r.FormValue("samo") != "1" {
		prije := h.oznakeLetve(r.Context(), st)
		n, err := repo.Obrisi(r.Context(), id)
		return porukaOkvira(n, prije, time.Now(), tkoUzima(st.Code)), err
	}
	k, err := repo.ObrisiSamo(r.Context(), id)
	if err != nil {
		return "", err
	}
	return porukaJedne(k, h.oznakeLetve(r.Context(), st), time.Now(), tkoUzima(st.Code)), nil
}

// porukaJedne je poruka kad je iz popisa obrisana samo oznaka k, a ostale
// oznake letve ostaju. Kad druga oznaka pokriva dio njezina vremena,
// prognoza ni nakon brisanja ne uzima sva očitanja iz tog vremena, pa
// poruka o prognozi ništa ne tvrdi.
func porukaJedne(k *models.KvarUredjaja, ostale []models.KvarUredjaja, sada time.Time, tko string) string {
	if k == nil {
		return porukaBrisanja(1, tko)
	}
	if druga := prvaOtvorena(ostale); druga != nil && k.Aktivan() {
		return "Oznaka kvara je obrisana. Druga otvorena oznaka ostaje: uređaj je u kvaru od " + satOznake(druga.Od) +
			" i " + strings.ToLower(tko) + " njegova očitanja ne uzima."
	}
	if pokrivaJos(*k, ostale, sada) {
		return brisanjeOznaka(1)
	}
	return porukaBrisanja(1, tko)
}

// porukaOkvira je poruka kad je gumb u okviru obrisao n otvorenih oznaka;
// prije su oznake letve prije brisanja. Zatvorene ostaju, pa kad pokrivaju
// dio vremena obrisanih, poruka o prognozi ništa ne tvrdi.
func porukaOkvira(n int, prije []models.KvarUredjaja, sada time.Time, tko string) string {
	if otvorenePokrivaZatvorena(prije, sada) {
		return brisanjeOznaka(n)
	}
	return porukaBrisanja(n, tko)
}

// otvorenePokrivaZatvorena javlja pokriva li neka zatvorena oznaka dio vremena
// neke od otvorenih oznaka letve.
func otvorenePokrivaZatvorena(oznake []models.KvarUredjaja, sada time.Time) bool {
	var otvorene, zatvorene []models.KvarUredjaja
	for _, o := range oznake {
		if o.Aktivan() {
			otvorene = append(otvorene, o)
		} else {
			zatvorene = append(zatvorene, o)
		}
	}
	for _, o := range otvorene {
		if pokrivaJos(o, zatvorene, sada) {
			return true
		}
	}
	return false
}

// pokrivaJos kaže pokriva li koja od ostalih oznaka letve dio vremena
// oznake k (dvije otvorene s dva računala zatvaraju se zajedno, a nova
// smije početi u satu zatvaranja stare). Otvorena oznaka traje do sada.
func pokrivaJos(k models.KvarUredjaja, ostale []models.KvarUredjaja, sada time.Time) bool {
	for _, o := range ostale {
		if !o.Od.After(krajOznake(k, sada)) && !krajOznake(o, sada).Before(k.Od) {
			return true
		}
	}
	return false
}

// krajOznake je kraj oznake, a otvorene sada.
func krajOznake(o models.KvarUredjaja, sada time.Time) time.Time {
	if o.Aktivan() {
		return sada
	}
	return *o.Do
}

// vecZatvorena je poruka kad je oznaka iz okvira u međuvremenu zatvorena
// (stranica otvorena od prije, zatvorio ju je netko drugi): ništa nije
// promijenjeno. Uz drugu otvorenu oznaku uređaj je po njoj i dalje
// označen, pa poruka to kaže i daje uputu za isti gumb (Odluke
// (18. 12. 2026.)).
func (h *ReadingsHandler) vecZatvorena(ctx context.Context, st *models.Station, sto, uputa string) string {
	p := "Ništa nije " + sto + ": ta je oznaka kvara u međuvremenu zatvorena."
	if druga := prvaOtvorena(h.oznakeLetve(ctx, st)); druga != nil {
		p += " Uređaj je i dalje označen kao pokvaren od " + satOznake(druga.Od) + ". " + uputa
	}
	return p
}

// porukaBrisanja je poruka kad je obrisano n oznaka; tko je onaj tko
// očitanja opet uzima (tkoUzima).
func porukaBrisanja(n int, tko string) string {
	if n > 1 {
		return brisanjeOznaka(n) + " " + tko + " opet uzima očitanja uređaja iz vremena oznaka."
	}
	return brisanjeOznaka(n) + " " + tko + " opet uzima očitanja uređaja iz vremena oznake."
}

// brisanjeOznaka je prva rečenica poruke kad je obrisano n oznaka, bez
// tvrdnje o prognozi.
func brisanjeOznaka(n int) string {
	if n > 1 {
		return "Sve otvorene oznake kvara (" + strconv.Itoa(n) + ") obrisane su kao pogrešne."
	}
	return "Oznaka kvara je obrisana kao pogrešna."
}

// prvaOtvorena je najranija otvorena oznaka; nil kad je nema. Uz dvije
// otvorene (dva računala bez veze) obrazac i provjera pri spremanju
// (uzOtvorenu) gledaju istu oznaku.
func prvaOtvorena(oznake []models.KvarUredjaja) *models.KvarUredjaja {
	var prva *models.KvarUredjaja
	for i := range oznake {
		if o := &oznake[i]; o.Aktivan() && (prva == nil || o.Od.Before(prva.Od)) {
			prva = o
		}
	}
	return prva
}

const porukaOznakaKvaraNeCita = "Oznaka kvara trenutačno se ne da pročitati. Pokušaj ponovno."

// oznakaLetve provjerava da oznaka iz adrese postoji i pripada letvi iz
// adrese, i vraća je; ok je false kad nije ili kad se ne da pročitati, a
// odgovor je tada već poslan.
func (h *ReadingsHandler) oznakaLetve(w http.ResponseWriter, r *http.Request) (*models.Station, *models.KvarUredjaja, string, bool) {
	st, back, ok := h.letvaOznake(w, r, false)
	if !ok {
		return nil, nil, "", false
	}
	k, err := h.repoOznaka().Kvar(r.Context(), r.PathValue("kvar"))
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			log.Printf("čitanje oznake kvara (%s/%s): %v", st.Code, r.PathValue("kvar"), err)
		}
		redirectWith(w, r, back, "error", porukaOznakaKvaraNeCita)
		return nil, nil, "", false
	}
	if k == nil || k.Letva != st.Code {
		h.zaboraviStanje(st.Code) // okvir sa zastarjelom oznakom ne smije ostati
		redirectWith(w, r, back, "error", "Oznaka kvara nije pronađena; možda ju je netko u međuvremenu obrisao.")
		return nil, nil, "", false
	}
	return st, k, back, true
}

// porukaOznakeKvara je razlog greške riječima korisnika; grešku baze
// zabilježi i kaže da se pokuša ponovno.
func porukaOznakeKvara(err error) string {
	for _, poznata := range []error{models.ErrPocetakKvara, models.ErrKvarUBuducnosti, models.ErrKrajKvara,
		models.ErrDugRazlogKvara, models.ErrKvarVecOznacen, models.ErrLetvaKvara} {
		if errors.Is(err, poznata) {
			return err.Error() + "."
		}
	}
	log.Printf("oznaka kvara mjernog uređaja: %v", err)
	return "spremanje nije uspjelo. Pokušaj ponovno."
}

// zaboraviStanje briše zapamćeno stanje kvara letve, da se promjena oznake
// vidi odmah.
func (h *ReadingsHandler) zaboraviStanje(sifra string) {
	if z, ok := h.mjerila().(interface{ Zaboravi(string) }); ok {
		z.Zaboravi(sifra)
	}
}

// uskladiPragObrane usklađuje prijelaz praga epizoda obrane ove letve nakon
// promjene ručne oznake kvara; greška ne poništava već spremljenu oznaku.
func (h *ReadingsHandler) uskladiPragObrane(ctx context.Context, st *models.Station) {
	if h.akti == nil {
		return
	}
	akti := h.akti()
	if akti == nil {
		return
	}
	for _, u := range akti.UskladiPragLetve(ctx, st.ID.String()) {
		log.Printf("oznake kvara letve %s: %s", st.Code, u)
	}
}
