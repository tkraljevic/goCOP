package bp16

// Uvoz obilazaka terena iz zbirke evidencije_obilaska u Directusu VGI
// Baranja u zadatke vodočuvara i njihove dnevne listove.
//
// Obilazak je zadatak: netko ga je zadao, vodočuvar ga je dobio za određeni
// dan, i ponegdje je upisao što je zatekao. Dvije trećine nemaju taj upis, i
// to nije propust vodočuvara: aplikacija u kojoj su zadatke dobivali nije
// upisa nema. Upisi o izvršenju vodili su se, ali aplikacija nije bila
// službena, pa ih dio vodočuvara nije radio. Zato takav zadatak ne stoji kao
// neobavljen nego kao zadatak bez upisanog odgovora, s objašnjenjem zašto.
//
// Listovi koji iz ovoga nastanu su rekonstrukcija: nisu vođeni u goCOP-u,
// nemaju potpis ni ovjeru i ne uzimaju brojeve iz vodočuvareve knjige.

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
	"gocop/internal/sadrzaj"
	"gocop/internal/slike"
)

// obilazakRow je zapis zbirke evidencije_obilaska
type obilazakRow struct {
	ID          int             `json:"id_obilasci"`
	Status      string          `json:"status"`
	DateCreated string          `json:"date_created"`
	UserCreated string          `json:"user_created"`
	Dodijeljeno string          `json:"dodijeljeno"`
	Datum       string          `json:"datum"`
	VrijemeOd   string          `json:"vrijeme_od"`
	VrijemeDo   string          `json:"vrijeme_do"`
	Opis        string          `json:"opis_aktivnosti"`
	Napomena    string          `json:"napomena"`
	Udaljenost  json.RawMessage `json:"udaljenost"`
	Lokacija    json.RawMessage `json:"lokacija"`
	Foto1       string          `json:"foto_1"`
	Foto2       string          `json:"foto_2"`
	Foto3       string          `json:"foto_3"`
}

// ObilasciRepo je što uvoz treba od dnevnika vodočuvara
type ObilasciRepo interface {
	ZadatakPoIzvoru(ctx context.Context, izvor string) (*models.Zadatak, error)
	SaveZadatak(ctx context.Context, z *models.Zadatak) error
	ZaDan(ctx context.Context, userID string, dan time.Time) (*models.VodocuvarskiList, error)
	Get(ctx context.Context, id string) (*models.VodocuvarskiList, error) // list po oznaci; nil kad ga nema
	Save(ctx context.Context, l *models.VodocuvarskiList) error
	SavePrilog(ctx context.Context, listID, prilogID string, b []byte) error
}

// ObilasciDeps je što uvoz treba od programa
type ObilasciDeps struct {
	Vodocuvar ObilasciRepo
	Knjiga    Knjiga                   // zna što je u goCOP-u obrisano
	Korisnici map[string]KorisnikUvoza // po imenu i prezimenu kako stoji u Directusu
	Podrucja  map[string]int           // područje po vodočuvaru (ime), 0 = iz sektora
	Sektor    string
	Cvor      string
	Datoteka  func(ctx context.Context, id, upit string) ([]byte, error) // Directus /assets ili podmapa assets
	// ProvjeriFotografiju kaže zašto fotografije nema; samo za uvoz iz mape
	ProvjeriFotografiju func(id string) error
	BezFotografija      bool // uvezi i kad neka fotografija u mapi nedostaje
	BezVremena          bool // uvezi i kad zbirke s vremenom dana nema
	// SamoArhivirane preskače obilaske koji su još u planu: oni su živi
	// zadaci u staroj aplikaciji, a ne povijest
	SamoArhivirane bool
	// Meteo daje vremenske prilike za dan iz arhive (Open-Meteo) kad ih
	// stara evidencija za taj dan nema; prazno kad se ne može dohvatiti
	Meteo  func(ctx context.Context, dan time.Time) string
	DryRun bool
	Log    func(string, ...any)
}

// ObilasciReport je izvješće uvoza
type ObilasciReport struct {
	Ukupno, Upisano, Postoje, Preskoceno, BezKorisnika  int
	Listova, SOdgovorom, BezOdgovora, Slika, SObuhvatom int
	VrijemeIzEvidencije, VrijemeIzArhive                int
	// TraziVrijeme su, u pregledu, dani kojima vremena u BP16 nema, pa će ga
	// upis tražiti u arhivi Open-Meteo. ListoviBezVremena su novi listovi za
	// koje ga ni arhiva nije dala ili se nema gdje tražiti.
	TraziVrijeme      []string
	ListoviBezVremena []string
	Dopune            []string // preneseni obilasci kojima se dodaju fotografije, broje se i pod Postoje
	// NaPredanomListu su obilasci dana za koji je vodočuvar u goCOP-u već
	// predao svoj list, a Obrisano obilasci dana kojem je list ondje obrisan;
	// uvoz ih preskače
	NaPredanomListu, Obrisano int
	Razlike                   []string // preneseni obilasci kojima se tekst razlikuje od BP16
	Nepoznati                 map[string]int
	SpojenaImena              []string // osobe kojima se ime i račun razlikuju samo razmakom ili zapisom slova
	Fotografije               Fotografije
	Neprenesene               []string // fotografije koje pri upisu nisu prenesene, s razlogom
	Upozorenja                []string // primjedbe na izvoz koje uvoz ne prekidaju
	osobe                     poOsobi
	DryRun                    bool
}

// Summary sažima izvješće u jedan redak
func (r ObilasciReport) Summary() string {
	return fmt.Sprintf("%d obilazaka: %d %s, %d već postoji, %d još u planu, %d preskočeno zbog osobe; %d listova, %d s odgovorom, %d bez odgovora, %d fotografija, %d s ucrtanim obuhvatom",
		r.Ukupno, r.Upisano, upisanoIliZaUpis(r.DryRun), r.Postoje, r.Preskoceno, r.BezKorisnika, r.Listova, r.SOdgovorom, r.BezOdgovora, r.Slika, r.SObuhvatom) +
		fmt.Sprintf("; vrijeme: %d iz evidencije", r.VrijemeIzEvidencije) + r.opisArhive() +
		akoIma(", na danima kojima je list već predan %d", r.NaPredanomListu) + akoIma(tekstObrisano, r.Obrisano) + akoIma(tekstRazlika, len(r.Razlike)) +
		akoIma(tekstDopuna, len(r.Dopune))
}

// opisArhive je dio sažetka o vremenu iz arhive; pregled ga ne dohvaća, pa
// kaže za koliko će ga dana upis tražiti
func (r ObilasciReport) opisArhive() string {
	if r.DryRun {
		return fmt.Sprintf(", iz arhive se traži pri upisu za dana %d", len(r.TraziVrijeme))
	}
	return fmt.Sprintf(", %d iz arhive", r.VrijemeIzArhive) + akoIma(", listova bez vremena %d", len(r.ListoviBezVremena))
}

// PoOsobi je tablica upisanog po osobi i branjenom području
func (r ObilasciReport) PoOsobi() []RedakOsobe { return r.osobe.retci() }

// RunObilasci prenosi obilaske u zadatke i rekonstruirane dnevne listove.
// Ponovni uvoz preskače ono što je već preneseno, osim fotografija koje
// ranije nisu stigle, pa se smije ponavljati dok se stara evidencija ne
// ugasi.
func RunObilasci(ctx context.Context, src Source, deps ObilasciDeps) (ObilasciReport, error) {
	rep := ObilasciReport{Nepoznati: map[string]int{}, DryRun: deps.DryRun, osobe: poOsobi{}}
	u := &uvozObilazaka{deps: deps, rep: &rep, logf: zapisnik(deps.Log), prebrojeni: map[string]bool{}}
	zbirke, upozorenja, err := procitaj(ctx, src, zbirkeObilazaka, deps.BezVremena)
	rep.Upozorenja = upozorenja
	if err != nil {
		return rep, err
	}
	u.osobe = osobeIz(zbirke, deps.Korisnici)
	u.vrijeme = vrijemeZaList(zbirke)
	obilasci := obilasciPoDanu(zbirke)
	rep.Ukupno = len(obilasci)
	rep.Fotografije = provjeriFotografije(ctx, deps.ProvjeriFotografiju, u.fotografijeObilazaka(obilasci), u.logf)
	if err := rep.Fotografije.zapreka(deps.DryRun || deps.BezFotografija); err != nil {
		return rep, err
	}
	for _, o := range obilasci {
		if err := u.uvezi(ctx, o); err != nil {
			return rep, fmt.Errorf("obilazak %d: %w", o.ID, err)
		}
	}
	rep.SpojenaImena = u.osobe.spojenaImena()
	return rep, nil
}

// fotografijeObilazaka su fotografije obilazaka koje uvoz prenosi
func (u *uvozObilazaka) fotografijeObilazaka(obilasci []obilazakRow) []fotografijaZapisa {
	var out []fotografijaZapisa
	for _, o := range obilasci {
		if u.josUPlanu(o) {
			continue
		}
		for _, id := range navedene(o.Foto1, o.Foto2, o.Foto3) {
			out = append(out, fotografijaZapisa{fmt.Sprintf("obilazak %d od %s", o.ID, o.Datum), id})
		}
	}
	return out
}

// josUPlanu javlja da obilazak u staroj evidenciji nije završen, a uvoze se
// samo arhivirani
func (u *uvozObilazaka) josUPlanu(o obilazakRow) bool {
	return u.deps.SamoArhivirane && strings.ToLower(strings.TrimSpace(o.Status)) != "arhivirano"
}

// uvozObilazaka je stanje jednog uvoza obilazaka: što uvoz treba od
// programa, izvješće i ono što je pročitao prije prvog obilaska
type uvozObilazaka struct {
	deps    ObilasciDeps
	rep     *ObilasciReport
	logf    func(string, ...any)
	osobe   osobeBP16
	vrijeme map[string]vrijemeDana // vrijeme i vodostaji iz stare evidencije, po danu
	// prebrojeni su listovi koje bi pregled otvorio, po osobi i danu
	prebrojeni map[string]bool
}

// vrijemeZaList je vrijeme i vodostaji kakve je vodočuvar tog dana imao pred
// sobom, po danu; od dva zapisa istog dana vrijedi prvi
func vrijemeZaList(zbirke procitano) map[string]vrijemeDana {
	vrijeme := map[string]vrijemeDana{}
	for _, v := range redovi[weatherRow](zbirke, zbirkaVremena) {
		if _, ima := vrijeme[v.Datum]; !ima && v.Datum != "" {
			vrijeme[v.Datum] = vrijemeDana{Prilike: sredi(tekstPolja(v.Opisno)), Vodostaji: sredi(tekstPolja(v.Vodostaji))}
		}
	}
	return vrijeme
}

// obilasciPoDanu su obilasci poredani po danu, a unutar dana po broju, jer
// tim redom zadaci stoje na listu dana
func obilasciPoDanu(zbirke procitano) []obilazakRow {
	out := redovi[obilazakRow](zbirke, "evidencije_obilaska")
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Datum != out[j].Datum {
			return out[i].Datum < out[j].Datum
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// uvezi prenosi jedan obilazak. Prenesenom dopuni fotografije koje mu
// nedostaju, a preskače obilazak koji je još u planu, onaj kojem se ne zna
// vodočuvar ili dan i onaj čiji list dana više ne prima upis.
func (u *uvozObilazaka) uvezi(ctx context.Context, o obilazakRow) error {
	izvor := fmt.Sprintf("bp16:evidencije_obilaska:%d", o.ID)
	prenesen, err := u.deps.Vodocuvar.ZadatakPoIzvoru(ctx, izvor)
	if err != nil {
		return fmt.Errorf("čitanje prenesenog zadatka: %w", err)
	}
	if prenesen != nil {
		return u.dopuni(ctx, o, izvor, prenesen)
	}
	k, dan, ok := u.osobaIDan(o)
	if !ok {
		return nil
	}
	l, prima, err := u.listZaUpis(ctx, k, dan)
	if err != nil || !prima {
		return err
	}
	return u.prenesi(ctx, o, k, u.zadatak(o, izvor, k, dan), l)
}

// listZaUpis je list koji vodočuvar za taj dan već ima, nil kad ga nema, i
// prima li obilazak. List koji je vodočuvar sam predao ne prima: potpisani
// izvornik obilaska nema, pa bi se list i izvornik razišli. Ne vraća se ni
// list koji je u goCOP-u obrisan.
func (u *uvozObilazaka) listZaUpis(ctx context.Context, k KorisnikUvoza, dan time.Time) (*models.VodocuvarskiList, bool, error) {
	l, err := u.deps.Vodocuvar.ZaDan(ctx, k.ID, dan)
	if err != nil {
		return nil, false, fmt.Errorf("list dana: %w", err)
	}
	opis := k.Ime + ", list od " + dan.In(models.Zagreb).Format("2. 1. 2006.")
	if l != nil {
		if !potpisan(l) {
			return l, true, nil
		}
		u.rep.NaPredanomListu++
		u.rep.Nepoznati[opis+" već je predan u goCOP-u"]++
		return nil, false, nil
	}
	obrisan, err := obrisanoUKnjizi(ctx, u.deps.Knjiga, repository.EntityVodocuvarski, models.IDListaVodocuvara(k.ID, dan))
	if obrisan {
		u.rep.Obrisano++
		u.rep.Nepoznati[opis+" obrisan je u goCOP-u"]++
	}
	return nil, !obrisan, err
}

// potpisan javlja da je list predao sam vodočuvar; prenesen list nije
// potpisan
func potpisan(l *models.VodocuvarskiList) bool { return l.Predan() && !l.Rekonstrukcija }

// osobaIDan nalazi vodočuvara, s područjem i sektorom, i dan obilaska.
// Obilazak koji je još u planu (kad se uvoze samo arhivirani), obilazak
// osobe koja se ne može odrediti ili nema područje i obilazak nečitljivog
// dana izvješće broji, a uvoz ih preskače.
func (u *uvozObilazaka) osobaIDan(o obilazakRow) (KorisnikUvoza, time.Time, bool) {
	if u.josUPlanu(o) {
		u.rep.Preskoceno++
		return KorisnikUvoza{}, time.Time{}, false
	}
	k, razlog := u.osobe.racun(o.Dodijeljeno)
	if razlog == "" {
		k.AreaID, k.Sektor = u.podrucjeISektor(k)
		if k.AreaID <= 0 {
			razlog = bezPodrucja(k.Ime)
		}
	}
	if razlog != "" {
		u.rep.BezKorisnika++
		u.rep.Nepoznati[razlog]++
		return k, time.Time{}, false
	}
	dan, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(o.Datum), models.Zagreb)
	if err != nil {
		u.rep.Nepoznati["nečitljiv datum „"+o.Datum+"”"]++
		u.logf("  obilazak %d nije uvezen: datum „%s” nije čitljiv, treba kao 2025-06-01", o.ID, o.Datum)
		return k, time.Time{}, false
	}
	return k, dan, true
}

// zadatak slaže zadatak iz obilaska; oznaka je izvedena iz izvora, pa je
// ista pri svakom uvozu
func (u *uvozObilazaka) zadatak(o obilazakRow, izvor string, k KorisnikUvoza, dan time.Time) *models.Zadatak {
	z := &models.Zadatak{
		ID:     uuid.NewSHA1(uuid.NameSpaceURL, []byte("gocop/"+izvor)).String(),
		UserID: k.ID, Sektor: k.Sektor, AreaID: k.AreaID,
		Tekst: sredi(o.Opis), ZadaoID: "", Zadao: u.osobe.imena[o.UserCreated], ZadanoAt: zadanoAt(o, dan), Za: dan,
		Izvor: izvor, Cvor: u.deps.Cvor,
		Od: sat(o.VrijemeOd), Do: sat(o.VrijemeDo), Udaljenost: broj(o.Udaljenost),
	}
	u.odgovor(z, o, dan)
	if g := geometrija(o.Lokacija); g != "" {
		z.Obuhvat = g
		u.rep.SObuhvatom++
	}
	return z
}

// podrucjeISektor su branjeno područje i sektor zadatka. Područje je iz
// popisa područja po vodočuvaru, a kad ga ondje nema ili je nula, iz
// zaduženja. Sektor je iz zaduženja, a bez njega sektor uvoza.
func (u *uvozObilazaka) podrucjeISektor(k KorisnikUvoza) (int, string) {
	area := k.AreaID
	if a, ok := u.deps.Podrucja[k.Ime]; ok && a > 0 {
		area = a
	}
	sektor := k.Sektor
	if sektor == "" {
		sektor = u.deps.Sektor
	}
	return area, sektor
}

// zadanoAt je kad je obilazak zadan; kad se vrijeme upisa ne da pročitati,
// zadan je na dan obilaska
func zadanoAt(o obilazakRow, dan time.Time) time.Time {
	if t, err := time.Parse(time.RFC3339, o.DateCreated); err == nil {
		return t.In(models.Zagreb)
	}
	return dan
}

// odgovor upisuje u zadatak ono što je vodočuvar zatekao. Bez upisa zadatak
// ne stoji kao neobavljen, nego kao zadatak bez odgovora, s objašnjenjem
// zašto ga nema.
func (u *uvozObilazaka) odgovor(z *models.Zadatak, o obilazakRow, dan time.Time) {
	z.Obavljeno = odgovorObilaska(o)
	if sredi(o.Napomena) == "" {
		z.Status = models.ZadatakBezOdgovora
		u.rep.BezOdgovora++
		return
	}
	z.Status = models.ZadatakObavljen
	kad := dan
	z.ObavljenoAt = &kad
	u.rep.SOdgovorom++
}

// odgovorObilaska je što je vodočuvar zatekao, a kad ništa nije upisao,
// objašnjenje zašto odgovora nema
func odgovorObilaska(o obilazakRow) string {
	if s := sredi(o.Napomena); s != "" {
		return s
	}
	return models.ObjasnjenjeBezOdgovora
}

// prenesi upisuje nov obilazak: fotografije, list dana i zadatak. Suhi
// prolaz samo broji.
func (u *uvozObilazaka) prenesi(ctx context.Context, o obilazakRow, k KorisnikUvoza, z *models.Zadatak, l *models.VodocuvarskiList) error {
	// fotografije obilaska: smanjene, u spremište sadržaja, kao prilozi lista
	prilozi, bajtovi := u.fotografije(ctx, o, z)
	if u.deps.DryRun {
		u.prebrojiList(o, k, z.Za, l)
	} else if err := upisiObilazak(ctx, u.deps.Vodocuvar, u.listDana(ctx, o, k, z, l), z, prilozi, bajtovi); err != nil {
		return err
	}
	u.rep.Upisano++
	u.rep.osobe.redak(k.Ime, z.AreaID).Novo.dodaj(z.Za)
	return nil
}

// fotografije preuzima i broji fotografije novog obilaska. Pregled uvoza iz
// mape broji ih po provjeri, bez čitanja i smanjivanja.
func (u *uvozObilazaka) fotografije(ctx context.Context, o obilazakRow, z *models.Zadatak) ([]models.PrilogLista, [][]byte) {
	if u.deps.DryRun && u.rep.Fotografije.provjerene {
		u.rep.Slika += u.rep.Fotografije.broj(navedene(o.Foto1, o.Foto2, o.Foto3))
		return nil, nil
	}
	prilozi, bajtovi := fotografijeObilaska(ctx, u.deps, o, z.Izvor, z.ID, nil, u.neprenesena)
	u.rep.Slika += len(prilozi)
	return prilozi, bajtovi
}

// neprenesena zapisuje fotografiju koja nije prenesena, u zapisnik i u
// izvješće
func (u *uvozObilazaka) neprenesena(oblik string, a ...any) {
	u.logf(oblik, a...)
	u.rep.Neprenesene = append(u.rep.Neprenesene, strings.TrimSpace(fmt.Sprintf(oblik, a...)))
}

// prebrojiList broji list koji bi uvoz otvorio i vrijeme koje bi na njega
// upisao; vrijeme iz arhive pregled ne dohvaća, nego kaže za koje će ga dane
// upis tražiti
func (u *uvozObilazaka) prebrojiList(o obilazakRow, k KorisnikUvoza, dan time.Time, l *models.VodocuvarskiList) {
	kljuc := k.ID + "|" + o.Datum
	if l != nil || u.prebrojeni[kljuc] {
		return
	}
	u.prebrojeni[kljuc] = true
	u.rep.Listova++
	if u.vrijeme[o.Datum].Prilike != "" {
		u.rep.VrijemeIzEvidencije++
		return
	}
	if u.deps.Meteo == nil {
		u.bezVremena(k.Ime, dan)
	} else if !slices.Contains(u.rep.TraziVrijeme, o.Datum) {
		u.rep.TraziVrijeme = append(u.rep.TraziVrijeme, o.Datum)
	}
}

// bezVremena pamti list koji ostaje bez vremena
func (u *uvozObilazaka) bezVremena(ime string, dan time.Time) {
	u.rep.ListoviBezVremena = append(u.rep.ListoviBezVremena, ime+", "+dan.In(models.Zagreb).Format("2. 1. 2006."))
}

// listDana je list vodočuvara za dan obilaska: postojeći l, a bez njega nov,
// označen kao rekonstrukcija
func (u *uvozObilazaka) listDana(ctx context.Context, o obilazakRow, k KorisnikUvoza, z *models.Zadatak, l *models.VodocuvarskiList) *models.VodocuvarskiList {
	if l != nil {
		return l
	}
	l = &models.VodocuvarskiList{
		UserID: k.ID, Ime: k.Ime, Sektor: z.Sektor, AreaID: z.AreaID, Datum: z.Za,
		Rekonstrukcija: true, Izvor: "bp16:evidencije_obilaska",
		Cvor: u.deps.Cvor,
	}
	u.vrijemeNaList(ctx, l, o.Datum)
	u.rep.Listova++
	return l
}

// vrijemeNaList upisuje na nov list vrijeme i vodostaje dana iz stare
// evidencije, a kad vremena ondje nema, vrijeme iz arhive
func (u *uvozObilazaka) vrijemeNaList(ctx context.Context, l *models.VodocuvarskiList, datum string) {
	if v, ima := u.vrijeme[datum]; ima && v.Prilike != "" {
		l.Prilike, l.Ocitanja = v.Prilike, v.Vodostaji
		u.rep.VrijemeIzEvidencije++
		return
	}
	if u.deps.Meteo != nil {
		l.Prilike = u.deps.Meteo(ctx, l.Datum)
	}
	if l.Prilike == "" {
		u.bezVremena(l.Ime, l.Datum)
		return
	}
	u.rep.VrijemeIzArhive++
}

// upisiObilazak stavlja zadatak i fotografije obilaska na list dana i
// sprema fotografije, list i zadatak, tim redom. Fotografije idu prve, pa
// list ne nosi opis fotografije koje nema: opis jednom upisan na prenesen
// list ostaje na njemu i na drugim čvorovima. Zadatak ide zadnji jer po
// njemu ponovni uvoz zna da je obilazak prenesen: kad spremanje stane
// prije njega, ponovni uvoz obilazak dovrši. Zadatak i fotografije koje je
// takav prekinut uvoz već stavio na list zamijene se, pa ih na listu ne bude
// dvaput.
func upisiObilazak(ctx context.Context, repo ObilasciRepo, l *models.VodocuvarskiList, z *models.Zadatak, prilozi []models.PrilogLista, bajtovi [][]byte) error {
	if err := spremiFotografije(ctx, repo, oznakaLista(l), prilozi, bajtovi); err != nil {
		return err
	}
	l.Zadaci = zamijeniIliDodaj(l.Zadaci, models.ZadatakNaListu{
		ID: z.ID, Tekst: z.Tekst, Zadao: z.Zadao, ZadanoAt: z.ZadanoAt, Status: z.Status,
		Obavljeno: z.Obavljeno, Od: z.Od, Do: z.Do, Udaljenost: z.Udaljenost, ImaObuhvat: z.Obuhvat != "",
	}, func(s models.ZadatakNaListu) string { return s.ID })
	staviFotografije(l, prilozi)
	if err := repo.Save(ctx, l); err != nil {
		return fmt.Errorf("list: %w", err)
	}
	z.ListID = l.ID
	if err := repo.SaveZadatak(ctx, z); err != nil {
		return fmt.Errorf("zadatak: %w", err)
	}
	return nil
}

// staviFotografije stavlja fotografije obilaska na list; fotografiju koju
// list već ima zamijeni, pa je na listu ne bude dvaput
func staviFotografije(l *models.VodocuvarskiList, prilozi []models.PrilogLista) {
	for _, pr := range prilozi {
		l.Prilozi = zamijeniIliDodaj(l.Prilozi, pr, func(p models.PrilogLista) string { return p.ID })
	}
}

// dopuni dodaje na list prenesenog obilaska fotografije koje
// Directus ranije nije dao. Zapis u zapisniku nije dovoljan, jer bi ponovni
// uvoz preneseni obilazak inače preskočio i fotografija ne bi stigla nikad
// (Odluke (13. 10. 2026.)). Zadatak ostaje kakav jest.
func (u *uvozObilazaka) dopuni(ctx context.Context, o obilazakRow, izvor string, z *models.Zadatak) error {
	u.rep.Postoje++
	ime := u.osobe.imeNaZapisu(o.Dodijeljeno, z.UserID)
	u.rep.osobe.redak(ime, z.AreaID).Postoji++
	if r := u.razlikeObilaska(o, z); r != "" {
		u.rep.Razlike = append(u.rep.Razlike, fmt.Sprintf("obilazak %d, %s, %s: %s", o.ID, ime, o.Datum, r))
	}
	l, err := u.listObilaska(ctx, o, z)
	if err != nil || l == nil {
		return err
	}
	n, err := u.dopuniList(ctx, o, izvor, z, l)
	if err != nil || n == 0 {
		return err
	}
	u.rep.Slika += n
	u.rep.Dopune = append(u.rep.Dopune, fmt.Sprintf("obilazak %d, %s, %s: %s", o.ID, ime, o.Datum, brojFotografija(n)))
	return nil
}

// dopuniList dodaje na list fotografije koje obilasku nedostaju i javlja
// koliko ih je. Pregled ih samo prebroji.
func (u *uvozObilazaka) dopuniList(ctx context.Context, o obilazakRow, izvor string, z *models.Zadatak, l *models.VodocuvarskiList) (int, error) {
	ima := priloziZadatka(l, z.ID)
	if u.deps.DryRun {
		nove := slices.DeleteFunc(navedene(o.Foto1, o.Foto2, o.Foto3), func(id string) bool { return ima[oznakaSlike(izvor, id)] })
		return u.rep.Fotografije.broj(nove), nil
	}
	prilozi, bajtovi := fotografijeObilaska(ctx, u.deps, o, izvor, z.ID, ima, u.neprenesena)
	if len(prilozi) == 0 {
		return 0, nil
	}
	if err := dodajFotografije(ctx, u.deps.Vodocuvar, l, prilozi, bajtovi); err != nil {
		return 0, err
	}
	u.logf(models.UzBrojHR(len(prilozi),
		"  obilazak %d: dodana je %d fotografija koja ranije nije stigla",
		"  obilazak %d: dodane su %d fotografije koje ranije nisu stigle",
		"  obilazak %d: dodano je %d fotografija koje ranije nisu stigle"), o.ID, len(prilozi))
	return len(prilozi), nil
}

// listObilaska je list na koji je obilazak prenesen, a nil kad nema što
// dopuniti. List se traži po oznaci iz zadatka, a ne po danu: kad
// vodočuvar za taj dan ima dva lista (dvostruki list s dva čvora), prvi
// list dana ne mora biti onaj na kojem zadatak stoji, pa bi fotografije
// stajale uz zadatak kojeg na tom listu nema. Zato se ni na list s kojeg je
// zadatak maknut ne dodaje ništa.
func (u *uvozObilazaka) listObilaska(ctx context.Context, o obilazakRow, z *models.Zadatak) (*models.VodocuvarskiList, error) {
	if !u.imaStoDopuniti(o) {
		return nil, nil
	}
	l, err := u.deps.Vodocuvar.Get(ctx, z.ListID)
	if err != nil {
		return nil, fmt.Errorf("list obilaska: %w", err)
	}
	switch {
	case l == nil:
		u.logf("  obilazak %d: list na koji je prenesen više ne postoji, pa fotografije koje nedostaju nisu dodane", o.ID)
		return nil, nil
	case potpisan(l):
		u.logf("  obilazak %d: list na koji je prenesen u međuvremenu je predan, pa fotografije koje nedostaju nisu dodane", o.ID)
		return nil, nil
	case !slices.ContainsFunc(l.Zadaci, func(s models.ZadatakNaListu) bool { return s.ID == z.ID }):
		u.logf("  obilazak %d: zadatak više nije na listu na koji je prenesen, pa fotografije koje nedostaju nisu dodane", o.ID)
		return nil, nil
	}
	return l, nil
}

// imaStoDopuniti javlja može li ponovni uvoz obilasku donijeti
// fotografije: obilazak ih ima i ima ih odakle preuzeti
func (u *uvozObilazaka) imaStoDopuniti(o obilazakRow) bool {
	return u.deps.Datoteka != nil && o.Foto1+o.Foto2+o.Foto3 != ""
}

// priloziZadatka su oznake fotografija koje zadatak već ima na listu
func priloziZadatka(l *models.VodocuvarskiList, zadatakID string) map[string]bool {
	ima := map[string]bool{}
	for _, pr := range l.Prilozi {
		if pr.ZadatakID == zadatakID {
			ima[pr.ID] = true
		}
	}
	return ima
}

// dodajFotografije sprema fotografije, a tek onda ih stavlja na list i
// sprema list, kao i pri prvom upisu obilaska: list ne nosi opis fotografije
// koje nema
func dodajFotografije(ctx context.Context, repo ObilasciRepo, l *models.VodocuvarskiList, prilozi []models.PrilogLista, bajtovi [][]byte) error {
	if err := spremiFotografije(ctx, repo, oznakaLista(l), prilozi, bajtovi); err != nil {
		return err
	}
	staviFotografije(l, prilozi)
	if err := repo.Save(ctx, l); err != nil {
		return fmt.Errorf("list: %w", err)
	}
	return nil
}

// fotografijeObilaska preuzima i smanjuje fotografije obilaska koje
// zadatak na listu još nema (ima, po oznaci priloga); broj u nazivu
// nastavlja se na fotografije koje već ima. Fotografija koju Directus ne da
// ili koja nije slika samo se zapiše.
func fotografijeObilaska(ctx context.Context, deps ObilasciDeps, o obilazakRow, izvor, zadatakID string, ima map[string]bool, logf func(string, ...any)) ([]models.PrilogLista, [][]byte) {
	if deps.Datoteka == nil {
		return nil, nil
	}
	var prilozi []models.PrilogLista
	var bajtovi [][]byte
	for _, fid := range []string{o.Foto1, o.Foto2, o.Foto3} {
		id := oznakaSlike(izvor, fid)
		if fid == "" || ima[id] {
			continue
		}
		jpg, w, h, ok := smanjenaFotografija(ctx, deps.Datoteka, o.ID, fid, logf)
		if !ok {
			continue
		}
		prilozi = append(prilozi, models.PrilogLista{
			ID:    id,
			Naziv: fmt.Sprintf("fotografija %d", len(ima)+len(prilozi)+1),
			Vrsta: "image/jpeg", Bajtova: len(jpg), Sirina: w, Visina: h,
			Sadrzaj: sadrzaj.Otisak(jpg), ZadatakID: zadatakID,
		})
		bajtovi = append(bajtovi, jpg)
	}
	return prilozi, bajtovi
}

// smanjenaFotografija preuzima izvornu fotografiju obilaska i smanjuje je;
// greška se zapiše, a fotografija preskoči
func smanjenaFotografija(ctx context.Context, datoteka func(ctx context.Context, id, upit string) ([]byte, error), oid int, fid string, logf func(string, ...any)) ([]byte, int, int, bool) {
	b, err := datoteka(ctx, fid, "")
	if err != nil {
		logf("  obilazak %d: fotografija %s: %v", oid, fid, err)
		return nil, 0, 0, false
	}
	jpg, w, h, err := slike.Smanji(b)
	if err != nil {
		logf("  obilazak %d: fotografija %s: %v", oid, fid, err)
		return nil, 0, 0, false
	}
	return jpg, w, h, true
}

// spremiFotografije sprema fotografije obilaska u spremište sadržaja, uz list
func spremiFotografije(ctx context.Context, repo ObilasciRepo, listID string, prilozi []models.PrilogLista, bajtovi [][]byte) error {
	for i, pr := range prilozi {
		if err := repo.SavePrilog(ctx, listID, pr.ID, bajtovi[i]); err != nil {
			return fmt.Errorf("prilog: %w", err)
		}
	}
	return nil
}

// oznakaLista je oznaka lista u dnevniku; nov list je dobiva pri prvom
// spremanju, iz osobe i dana
func oznakaLista(l *models.VodocuvarskiList) string {
	if l.ID != "" {
		return l.ID
	}
	return models.IDListaVodocuvara(l.UserID, l.Datum)
}

// zamijeniIliDodaj dodaje stavku na kraj popisa, a stavku iste oznake
// zamijeni na njezinu mjestu
func zamijeniIliDodaj[T any](popis []T, nova T, oznaka func(T) string) []T {
	for i := range popis {
		if oznaka(popis[i]) == oznaka(nova) {
			popis[i] = nova
			return popis
		}
	}
	return append(popis, nova)
}

// vrijemeDana je ono što je stara evidencija imala o danu
type vrijemeDana struct{ Prilike, Vodostaji string }

// sredi miče višak razmaka i tabulatora iz teksta stare evidencije; razmaci
// se sažimlju unutar retka, a retci ostaju
func sredi(s string) string {
	retci := strings.Split(s, "\n")
	for i, r := range retci {
		retci[i] = strings.Join(strings.Fields(r), " ")
	}
	return strings.TrimSpace(strings.Join(retci, "\n"))
}

// sat skraćuje "07:00:00" na "07:00"
func sat(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 5 {
		return s[:5]
	}
	return s
}

// broj čita udaljenost, koja u staroj evidenciji dolazi i kao broj i kao tekst
func broj(raw json.RawMessage) float64 {
	if len(raw) == 0 {
		return 0
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return f
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		var v float64
		if _, err := fmt.Sscanf(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), "%g", &v); err == nil {
			return v
		}
	}
	return 0
}

// geometrija vraća ono što je u staroj evidenciji rukom ucrtano na karti,
// kao GeoJSON tekst; prazno kad ništa nije ucrtano
func geometrija(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var g struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &g) != nil || g.Type == "" {
		return ""
	}
	return string(raw)
}
