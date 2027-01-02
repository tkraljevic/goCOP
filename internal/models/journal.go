package models

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Građevinski dnevnik: onaj koji izvođač vodi svaki dan, a Hrvatske vode
// nadziru. Tri su vrste, sve po branjenom području: dnevnik održavanja voda
// I. i II. reda (A.02), dnevnik održavanja kanala III. i IV. reda (A.03) i
// dnevnik obrane od poplava, koji se vodi po dionici dok traju mjere.
//
// Dnevnik ima naslovnicu (tko izvodi, tko nadzire, po kojem aktu), za svaki
// dan jedan list s uvjetima, osobljem i strojevima, a na listu upise: rad
// izvođača, te napomene, naloge i ocjene ovlaštenika ili rukovoditelja.
// Količine se ne upisuju — one idu u građevinsku knjigu.
type Journal struct {
	ID string `json:"id"`

	// Dnevnik COP-a veže se na CENTAR, dnevnik usluge na branjeno područje.
	//
	// Centar vodi jednu bilježnicu bez obzira gdje je obrana proglašena:
	// dežurni u Osijeku dežura zbog Virovitice, ali piše u dnevnik COP-a
	// Osijek, a ako i Virovitica ima dežurnog, njegov upis ide u isti taj
	// dnevnik pod njegovim imenom. Koja su područja u igri vidi se iz zapisa,
	// a ne iz zaglavlja — to nije svojstvo dnevnika nego onoga što se događa.
	CentarSektor   string `json:"centar_sektor,omitempty"`
	CentarPodrucje *int   `json:"centar_podrucje,omitempty"` // prazno kad vodi sektorski COP
	// CentarNaziv je ime centra iz registra — "COP Osijek", ne "sektor B".
	// Popunjava se pri čitanju i ne putuje razmjenom.
	CentarNaziv string `json:"-"`

	AreaID   int    `json:"area_id"`
	Kind     string `json:"kind"`  // JournalKind*
	Title    string `json:"title"` // naziv radova, npr. "A.02. Kanali I. i II. reda"
	Year     int    `json:"year"`
	Contract string `json:"contract"` // klasa/urbroj ugovora ili naziv

	// Rekonstrukcija: upisi preneseni iz starije evidencije; stvarni, ovjereni
	// listovi postoje zasebno i ovaj ih dnevnik ne zamjenjuje.
	//
	// To nije samo oznaka nego pravilo. U živom dnevniku zapis JEST dokument,
	// pa se ne prepravlja — ispravak je novi zapis uz stari. U prijepisu je
	// zapis samo preslika, a dokument je uvez na papiru; ondje je ispravljanje
	// krivo pročitanog jedino ispravno, jer presliku približava izvorniku.
	Reconstruction bool `json:"reconstruction"`

	// Dnevnik obrane vodi se po dionici, po potrebi i po objektu
	SectionCode string `json:"section_code,omitempty"`
	StructureID string `json:"structure_id,omitempty"`

	// Naslovnica
	Contractor        string `json:"contractor"`          // naziv i sjedište izvođača
	ContractorLead    string `json:"contractor_lead"`     // voditelj usluga / osoba koja vodi izvođenje
	ContractorLeadAct string `json:"contractor_lead_act"` // akt o imenovanju
	Supervisor        string `json:"supervisor"`          // ovlaštenik za praćenje ugovora / nadzorni inženjer
	SupervisorAct     string `json:"supervisor_act"`
	SupervisorDeputy  string `json:"supervisor_deputy"`
	ChiefSupervisor   string `json:"chief_supervisor"` // glavni nadzorni inženjer
	Investor          string `json:"investor"`

	StartedAt    *time.Time `json:"started_at,omitempty"`
	EndedAt      *time.Time `json:"ended_at,omitempty"`
	ZakljucioID  string     `json:"zakljucio_id,omitempty"`
	Zakljucio    string     `json:"zakljucio,omitempty"`
	ZakljucenoAt *time.Time `json:"zakljuceno_at,omitempty"`
	// OvjereniZapisi su oznake zapisa koji su ušli u potpisani PDF pri ovjeri;
	// nil za neovjerene dnevnike i dnevnike ovjerene u ranijem izdanju bez popisa.
	OvjereniZapisi *[]string `json:"ovjereni_zapisi,omitempty"`

	// Tko sad dežura u dnevniku COP-a. Operater dolaskom preuzme dežurstvo,
	// odlaskom ga preda; tko dođe za njim preuzme ga opet. Preuzimanje i
	// predaja su zapisi u dnevniku, a odrađeni razmak ide u plan dežurstava
	// kao dežurstvo u COP-u — pa iz toga slijedi i obračun sati.
	DezurniID  string     `json:"dezurni_id,omitempty"`
	DezurniIme string     `json:"dezurni_ime,omitempty"`
	DezurniOd  *time.Time `json:"dezurni_od,omitempty"`

	// Za vremenske prilike i vodostaje na listu
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
	Gauges    string   `json:"gauges"` // šifre postaja odvojene zarezom

	Notes     string    `json:"notes"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Izvedeno pri čitanju
	AreaName    string `json:"-"`
	SheetCount  int    `json:"-"`
	LastSheetOn string `json:"-"`
	OpenTasks   int    `json:"-"`
}

// Vrste dnevnika
const (
	JournalKindMaintenanceA02 = "ODRZAVANJE_A02"
	JournalKindMaintenanceA03 = "ODRZAVANJE_A03"
	JournalKindDefense        = "OBRANA"
)

// PopisDezurstava nije vrsta dnevnika nego popis: plan dežurstava stoji uz
// dnevnik COP-a, ali se otvara sa svoje kartice, kao da je svoj dnevnik.
const PopisDezurstava = "DEZURSTVA"

// JournalKinds su vrste redom kojim ih obrazac nudi
var JournalKinds = []string{JournalKindMaintenanceA02, JournalKindMaintenanceA03, JournalKindDefense}

// JournalKindsUsluga su vrste koje se otvaraju po branjenom području, s
// izvođačem i nadzorom. Obrana se ne otvara tako: njezin je dnevnik
// zapisnik dežurstva centra i otvara se u COP-u.
var JournalKindsUsluga = []string{JournalKindMaintenanceA02, JournalKindMaintenanceA03}

// IsJournalKind javlja je li vrsta poznata
func IsJournalKind(kind string) bool {
	for _, k := range JournalKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// Centar je centar obrane s brojem dnevnika, za birač na popisu.
type Centar struct {
	Sektor   string
	Naziv    string
	Dnevnika int
}

// JournalKindLabel vraća vrstu za prikaz. Na ekranima je dnevnik usluge
// „Dnevnik usluga A.02” (vode I. i II. reda) i „Dnevnik usluga A.03” (vode
// III. i IV. reda), Odluke (7. 11. 2026.); tiskani obrazac ima svoj natpis.
func JournalKindLabel(kind string) string {
	switch kind {
	case JournalKindMaintenanceA02:
		return "Dnevnik usluga A.02"
	case JournalKindMaintenanceA03:
		return "Dnevnik usluga A.03"
	case JournalKindDefense:
		return "Obrana od poplava"
	case PopisDezurstava:
		return "Plan dežurstava"
	}
	return kind
}

// KindLabel vraća vrstu dnevnika za prikaz
func (j Journal) KindLabel() string { return JournalKindLabel(j.Kind) }

// NetkoDezura javlja je li dežurstvo trenutno preuzeto
func (j Journal) NetkoDezura() bool { return j.DezurniID != "" && j.DezurniOd != nil }

func (j Journal) Ovjeren() bool { return j.ZakljucenoAt != nil }

// NosiAktivnuObranu javlja drži li dnevnik COP-a sektor u aktivnoj obrani:
// nije zaključen, ovjeren ni prijepis iz uveza. Bez takvog dnevnika sektor je
// u preventivnoj obrani.
func (j Journal) NosiAktivnuObranu() bool {
	return j.EndedAt == nil && !j.Reconstruction && !j.Ovjeren()
}

// StanjeCOP je oznaka stanja dnevnika COP-a na popisu: otvoren, zaključen
// koji čeka ovjeru, ovjeren ili prijepis iz uveza.
func (j Journal) StanjeCOP() string {
	switch {
	case j.Reconstruction:
		return "prijepis iz uveza"
	case j.Ovjeren():
		return "ovjeren"
	case j.EndedAt != nil:
		return "zaključen, čeka ovjeru"
	}
	return "otvoren"
}

// Pocetak je dan otvaranja dnevnika („12. 10. 2026.”), prazno bez početka.
func (j Journal) Pocetak() string { return danZaslona(j.StartedAt) }

// Razdoblje je od početka do kraja dnevnika, „14. 3. 2026. – 3. 5. 2026.”;
// bez kraja samo „od” početka, a bez početka crtica.
func (j Journal) Razdoblje() string {
	od, do := danZaslona(j.StartedAt), danZaslona(j.EndedAt)
	switch {
	case od == "":
		return "—"
	case do == "":
		return "od " + od
	}
	return od + " – " + do
}

func danZaslona(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.In(Zagreb).Format("2. 1. 2006.")
}

// DanaObrane je broj dana u kalendaru od početka dnevnika do kraja, a dok
// traje do danas, oba dana uključena (BrojDanaObrane). Bez početka je nula.
func (j Journal) DanaObrane(danas time.Time) int {
	if j.StartedAt == nil {
		return 0
	}
	kraj := danas
	if j.EndedAt != nil {
		kraj = *j.EndedAt
	}
	return BrojDanaObrane(*j.StartedAt, kraj)
}

// PostaviOvjereneZapise pamti oznake zapisa koji ulaze u potpisani PDF pri
// ovjeri; prazan popis ostaje neprazan pokazivač, da se razlikuje od dnevnika
// ovjerenog u ranijem izdanju bez popisa.
func (j *Journal) PostaviOvjereneZapise(zapisi []JournalEntry) {
	ids := make([]string, len(zapisi))
	for i, z := range zapisi {
		ids[i] = z.ID
	}
	j.OvjereniZapisi = &ids
}

// uOvjerenomPDF javlja je li oznaka zapisa u popisu zapisa potpisanog PDF-a;
// bez popisa (dnevnik ovjeren u ranijem izdanju) vraća false.
func (j Journal) uOvjerenomPDF(id string) bool {
	return j.OvjereniZapisi != nil && slices.Contains(*j.OvjereniZapisi, id)
}

// ZapisNakonOvjere javlja je li zapis upisan nakon ovjere dnevnika. Ovjeren
// dnevnik novi zapis ne prima, pa takav zapis najčešće stigne s računala koje
// ovjeru još nije imalo. Ostaje u dnevniku i prikazuje se s oznakom, a ovjera
// ostaje (Odluke (30. 10. 2026.)). Vrijeme upisa daje sat računala na kojem
// je zapis nastao; zapis koji je u popisu potpisanog PDF-a ovu oznaku nema.
func (j Journal) ZapisNakonOvjere(e JournalEntry) bool {
	return j.ZakljucenoAt != nil && !j.uOvjerenomPDF(e.ID) && e.CreatedAt.After(*j.ZakljucenoAt)
}

// ZapisNijeUOvjerenomPDF javlja da dnevnik ima popis zapisa potpisanog PDF-a,
// a ovaj zapis nije u njemu niti mu je vrijeme upisa poslije ovjere
// (ZapisNakonOvjere). Za dnevnike ovjerene u ranijem izdanju bez popisa vraća
// false.
func (j Journal) ZapisNijeUOvjerenomPDF(e JournalEntry) bool {
	return j.ZakljucenoAt != nil && j.OvjereniZapisi != nil && !j.uOvjerenomPDF(e.ID) && !j.ZapisNakonOvjere(e)
}

// ZapisIzmijenjenNakonOvjere javlja je li zapis koji je postojao prije ovjere
// izmijenjen ili storniran nakon nje. Ovjeren dnevnik ni to ne prima, pa i
// takva izmjena stiže s računala koje ovjeru još nije imalo; prikazuje se s
// oznakom, kao novi zapis.
func (j Journal) ZapisIzmijenjenNakonOvjere(e JournalEntry) bool {
	return j.ZakljucenoAt != nil && !j.ZapisNakonOvjere(e) && !j.ZapisNijeUOvjerenomPDF(e) &&
		e.UpdatedAt.After(*j.ZakljucenoAt) && e.UpdatedAt.After(e.CreatedAt)
}

// IsDefense govori vodi li se dnevnik po dionici dok traju mjere obrane
// SmijePrepravakZapisa javlja smije li se tekst zapisa mijenjati na mjestu.
//
// Samo u prijepisu. Ondje je zapis preslika uveza, pa se ispravak krivo
// pročitanog vraća prema izvorniku. U živom dnevniku zapis je sam dokument i
// ispravlja se novim zapisom uz stari, nikad prepravkom.
func (j Journal) SmijePrepravakZapisa() bool { return j.Reconstruction }

func (j Journal) IsDefense() bool { return j.Kind == JournalKindDefense }

// VodiFirma javlja navodi li naslovnica dnevnika usluge kao izvođača firmu
// s računa osobe u (OrgName). Oba su slobodan upis, pa se uspoređuje naziv
// do pravnog oblika i prvog zareza (jezgraNaziva), a on mora biti isti:
// „Primjer d.o.o., Primjerska 1” i „PRIMJER doo” jesu ista firma, a
// „Primjer” i „Primjer Primjerica d.d.” nisu. Prazan upis ne navodi nikoga.
// Voditelj usluga s naslovnice ne veže dnevnik ni uz koga: ime osobe svatko
// mijenja sam na svom profilu, a imenjaci rade i u drugim firmama (Odluke
// (8. 10. 2026.), pitanje 1: poslovođa vidi samo dnevnik svoje firme).
func (j Journal) VodiFirma(u *User) bool {
	if u == nil {
		return false
	}
	return istiNaziv(j.Contractor, u.OrgName)
}

// istiNaziv javlja navode li dva slobodna upisa isti naziv (jezgraNaziva);
// prazan upis ne navodi ništa
func istiNaziv(a, b string) bool {
	a, b = jezgraNaziva(a), jezgraNaziva(b)
	return a != "" && a == b
}

// jezgraNaziva je naziv firme ili osobe bez onoga što ga ne razlikuje:
// riječi do prvog zareza, malim slovima i bez interpunkcije, i bez pravnog
// oblika i svega iza njega (najčešće sjedište). „Primjer d. o. o.
// Primjerica”, „PRIMJER DOO” i „Primjer d.o.o., Primjerska 1” daju
// „primjer”; „Marko Markić, ing.” daje „marko markić”.
func jezgraNaziva(s string) string {
	s, _, _ = strings.Cut(s, ",")
	rijeci := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for i := 1; i < len(rijeci); i++ {
		if pocinjePravniOblik(rijeci[i:]) {
			return strings.Join(rijeci[:i], " ")
		}
	}
	return strings.Join(rijeci, " ")
}

// pravniOblici su pravni oblici firmi, napisani bez točaka
var pravniOblici = map[string]bool{"doo": true, "dd": true, "jdoo": true, "jtd": true, "kd": true}

// pocinjePravniOblik javlja počinju li riječi pravnim oblikom, napisanim
// skupa („doo”) ili slovo po slovo („d.o.o.”, „d. o. o.”)
func pocinjePravniOblik(rijeci []string) bool {
	spojeno := ""
	for _, r := range rijeci {
		spojeno += r
		if pravniOblici[spojeno] {
			return true
		}
		if len(r) > 1 || len(spojeno) >= 4 {
			return false
		}
	}
	return false
}

// Program vraća program radova kojem dnevnik pripada
func (j Journal) Program() string {
	switch j.Kind {
	case JournalKindMaintenanceA02, JournalKindDefense:
		return "A.02"
	case JournalKindMaintenanceA03:
		return "A.03"
	}
	return ""
}

// GaugeCodes vraća šifre postaja s naslovnice
func (j Journal) GaugeCodes() []string {
	var out []string
	for _, c := range strings.Split(j.Gauges, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// DisplayTitle je naziv dnevnika u popisu
func (j Journal) DisplayTitle() string {
	if j.Title != "" {
		return j.Title
	}
	t := j.KindLabel()
	if j.SectionCode != "" {
		t += " · " + j.SectionCode
	}
	return t
}

// JournalSheet je jedan list dnevnika: jedna ekipa jednog dana. Kad na
// istom danu radi više ekipa s različitim strojevima, svaka ima svoj list,
// kao i u tiskanom dnevniku (listovi 112 i 113 istog datuma).
type JournalSheet struct {
	ID        string    `json:"id"`
	JournalID string    `json:"journal_id"`
	Number    int       `json:"number"` // redni broj lista
	Date      time.Time `json:"date"`   // dan, bez sata
	Label     string    `json:"label"`  // ekipa ili gradilište, kad ih je više u danu

	// Uvjeti
	Conditions    string   `json:"conditions"` // opisno: toplo, kišovito, visok vodostaj...
	Temperature   *float64 `json:"temperature,omitempty"`
	WindFrom      *float64 `json:"wind_from,omitempty"` // m/s
	WindTo        *float64 `json:"wind_to,omitempty"`
	Pressure      *float64 `json:"pressure,omitempty"`      // hPa
	Precipitation *float64 `json:"precipitation,omitempty"` // mm
	WeatherSource string   `json:"weather_source"`          // odakle vremenske prilike: OPEN_METEO, RUČNO
	WaterLevels   string   `json:"water_levels"`            // "Drava - Belišće: 276 cm, ..."
	Rating        int      `json:"rating"`                  // 5 odlični … 1 nemogući, 0 neocijenjeno
	RatingNote    string   `json:"rating_note"`             // obrazloženje, obvezno kad su uvjeti nemogući

	// VodostajiPrograma je tekst vodostaja koji je program zadnji put sam
	// upisao na list. Kad se WaterLevels od njega razlikuje, vodostaje je
	// netko upisao ili promijenio rukom (RucniVodostaji). Spremanje lista
	// koje polje isprazni ili promijeni briše ga, pa ni isti tekst upisan
	// poslije rukom nije programski. Ne prikazuje se.
	VodostajiPrograma string `json:"vodostaji_programa,omitempty"`

	// Struktura osoblja i strojeva: "ULOGA:broj;ULOGA:broj"
	Staff    string `json:"staff"`
	Machines string `json:"machines"`

	// Potvrde lista: izvođač i nadzor
	ContractorConfirmedBy string     `json:"contractor_confirmed_by"`
	ContractorConfirmedAt *time.Time `json:"contractor_confirmed_at,omitempty"`
	SupervisorConfirmedBy string     `json:"supervisor_confirmed_by"`
	SupervisorConfirmedAt *time.Time `json:"supervisor_confirmed_at,omitempty"`

	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Izvedeno pri čitanju
	EntryCount int `json:"-"`
}

// RucniVodostaji javlja jesu li vodostaje na listu upisali ili promijenili
// rukom: polje nije prazno, a razlikuje se od teksta koji je program zadnji
// put sam upisao (VodostajiPrograma). Razmaci i prijelomi redaka se ne
// gledaju, jer ih obrazac smije promijeniti. List na kojem se to ne zna
// (stari list, list sa starijeg programa) nema teksta programa, pa su mu
// vodostaji ručni.
func (s JournalSheet) RucniVodostaji() bool {
	upisano := strings.Join(strings.Fields(s.WaterLevels), " ")
	return upisano != "" && upisano != strings.Join(strings.Fields(s.VodostajiPrograma), " ")
}

// DateKey je dan lista u obliku 2006-01-02
func (s JournalSheet) DateKey() string { return s.Date.Format("2006-01-02") }

// WeatherText slaže vremenske prilike u redak lista
func (s JournalSheet) WeatherText() string {
	var parts []string
	if s.Temperature != nil {
		parts = append(parts, fmt.Sprintf("temperatura zraka: %.0f°C", *s.Temperature))
	}
	switch {
	case s.WindFrom != nil && s.WindTo != nil:
		parts = append(parts, fmt.Sprintf("brzina vjetra: %.0f - %.0f m/s", *s.WindFrom, *s.WindTo))
	case s.WindFrom != nil:
		parts = append(parts, fmt.Sprintf("brzina vjetra: %.0f m/s", *s.WindFrom))
	case s.WindTo != nil:
		parts = append(parts, fmt.Sprintf("brzina vjetra: do %.0f m/s", *s.WindTo))
	}
	if s.Pressure != nil {
		parts = append(parts, fmt.Sprintf("tlak zraka: %.0f hPa", *s.Pressure))
	}
	if s.Precipitation != nil {
		parts = append(parts, fmt.Sprintf("oborine: %.1f mm", *s.Precipitation))
	}
	return strings.Join(parts, ", ")
}

// RatingLabel vraća ocjenu uvjeta za prikaz
func RatingLabel(n int) string {
	switch n {
	case 5:
		return "5. odlični"
	case 4:
		return "4. vrlo dobri"
	case 3:
		return "3. dobri"
	case 2:
		return "2. dovoljni"
	case 1:
		return "1. nemogući"
	}
	return "neocijenjeno"
}

// RatingLabel vraća ocjenu uvjeta lista
func (s JournalSheet) RatingLabel() string { return RatingLabel(s.Rating) }

// Ratings su ocjene uvjeta redom kojim ih obrazac nudi
var Ratings = []int{5, 4, 3, 2, 1}

// IsConfirmed govori je li list potvrdio i izvođač i nadzor
func (s JournalSheet) IsConfirmed() bool {
	return s.ContractorConfirmedAt != nil && s.SupervisorConfirmedAt != nil
}

// PotvrdenoAt vraća vrijeme kad je list potvrđen s obje strane (kasniju
// potvrdu izvođača i nadzora), ili nil dok list nije potvrđen.
func (s JournalSheet) PotvrdenoAt() *time.Time {
	if !s.IsConfirmed() {
		return nil
	}
	if s.SupervisorConfirmedAt.After(*s.ContractorConfirmedAt) {
		return s.SupervisorConfirmedAt
	}
	return s.ContractorConfirmedAt
}

// PromjenaStanjaNaloga vraća kratak natpis s vremenom zadnje izmjene naloga
// poslije potvrde lista, ili prazno kad list nije potvrđen ili nalog nije
// mijenjan poslije potvrde. Natpis ne kaže da je promijenjeno baš stanje:
// isto vrijeme pomiče i odgovor davatelja na nalog.
func (s JournalSheet) PromjenaStanjaNaloga(e JournalEntry) string {
	if !e.IsTask() || e.Voided {
		return ""
	}
	potvrda := s.PotvrdenoAt()
	if potvrda == nil || !e.UpdatedAt.After(*potvrda) || !e.UpdatedAt.After(e.CreatedAt) {
		return ""
	}
	return "zadnja izmjena naloga " + e.UpdatedAt.In(Zagreb).Format("2. 1. 2006. 15:04")
}

// Count je jedna stavka strukture osoblja ili strojeva
type Count struct {
	Name string
	N    int
}

// ParseCounts čita "ULOGA:broj;ULOGA:broj". Broj je iza zadnje dvotočke,
// jer dvotočku smije imati i naziv („BAGER: veliki:2”).
func ParseCounts(s string) []Count {
	var out []Count
	for _, p := range strings.Split(s, ";") {
		i := strings.LastIndex(p, ":")
		if i < 0 {
			continue
		}
		name, n := p[:i], p[i+1:]
		v, err := strconv.Atoi(strings.TrimSpace(n))
		if err != nil || v <= 0 {
			continue
		}
		out = append(out, Count{Name: strings.TrimSpace(name), N: v})
	}
	return out
}

// JoinCounts slaže stavke natrag u tekst; nule se ispuštaju. Točka-zarez
// dijeli stavke, pa u nazivu postaje zarez.
func JoinCounts(counts []Count) string {
	var parts []string
	for _, c := range counts {
		if c.N > 0 && c.Name != "" {
			parts = append(parts, strings.ReplaceAll(c.Name, ";", ",")+":"+strconv.Itoa(c.N))
		}
	}
	return strings.Join(parts, ";")
}

// CountsText slaže stavke za čitanje: "VODITELJ USLUGA: 1, STROJAR: 4"
func CountsText(s string) string {
	var parts []string
	for _, c := range ParseCounts(s) {
		parts = append(parts, fmt.Sprintf("%s: %d", c.Name, c.N))
	}
	return strings.Join(parts, ", ")
}

// CountsSum je ukupan broj u zapisu "ULOGA:broj;…": „Struktura osoblja: 4”
func CountsSum(s string) int {
	n := 0
	for _, c := range ParseCounts(s) {
		n += c.N
	}
	return n
}

// StaffRoles su uloge osoblja izvođača, kako ih obrazac lista nabraja
var StaffRoles = []string{
	"VODITELJ USLUGA", "POSLOVOĐA", "VSS TEHNIČKE STRUKE", "VŠS TEHNIČKE STRUKE", "SSS TEHNIČKE STRUKE",
	"STROJAR", "VOZAČ", "VKV RADNIK", "KV RADNIK", "PKV RADNIK", "NKV RADNIK",
	"ZAVARIVAČ", "MEHANIČAR", "ELEKTRIČAR", "ZIDAR", "TESAR", "STOLAR",
}

// MachineTypes su vrste strojeva, alata i opreme iz obrasca lista
var MachineTypes = []string{
	"BAGER do 70kW", "BAGER do 100kW", "BAGER preko 100kW - duga ruka", "BAGER do 120kW", "BAGER preko 120kW",
	"KOMBINIRANI STROJ do 75kW", "UTOVARIVAČ do 75kW", "UTOVARIVAČ preko 75kW", "BULDOZER do 85kW", "BULDOZER preko 85kW",
	"VALJAK do 123 kW", "VALJAK preko 123 kW", "PUMPA ZA VODU", "KAMION DO 100kW", "KAMIONI i DAMPER preko 100kW",
	"PRIKOLICA ZA PRIJEVOZ STROJEVA", "STROJNA KRČILICA", "STROJNA MLATILICA s traktorom do 70kW",
	"STROJNA MLATILICA s traktorom preko 70kW", "TRAKTOR do 70kW", "TRAKTOR preko 70kW", "ŠKARE ZA SJEČU strojni priključak",
	"KOSILICA do 30kW", "KOSILICA preko 30kW", "PLOVNA KOSILICA", "REFULER", "VIBRONABIJAČI", "VIBRATOR",
	"AGREGAT ZA STRUJU", "MOTORNA PILA", "SJEKAČ", "TRIMER", "ČAMAC", "KOMPLET GEODETSKE OPREME",
	"PNEUMATSKI ČEKIĆ strojni priključak",
}

// ConditionWords su riječi kojima obrazac opisuje hidrometeorološke uvjete
var ConditionWords = []string{"sunčano", "toplo", "hladno", "oblačno", "vjetrovito", "kiša", "snijeg", "magla", "visok vodostaj", "nizak vodostaj"}

// JournalEntry je jedan upis na listu dnevnika.
//
// Upis nosi redni broj unutar dnevnika, bez rupa: to je kontrola da ništa
// nije obrisano. Zato se upis ne briše nego stornira — ostaje na listu s
// razlogom storniranja.
type JournalEntry struct {
	ID        string    `json:"id"`
	JournalID string    `json:"journal_id"`
	SheetID   string    `json:"sheet_id"`
	Number    int       `json:"number"` // redni broj u dnevniku
	Date      time.Time `json:"date"`
	Kind      string    `json:"kind"` // EntryKind*
	Side      string    `json:"side"` // EntrySide*: tko je upisao, izvođač ili nadzor

	// Gdje: lokacija iz popisa održavanja, ili dionica u obrani; dio i stacionaža
	MaintainedWaterID string `json:"maintained_water_id,omitempty"`
	SectionCode       string `json:"section_code,omitempty"`
	Place             string `json:"place"` // "Lijevoobalni nasip 19+430 - 23+260", "CS Draž"

	// Što: stavka radova, ili slobodan tekst
	WorkItemID string   `json:"work_item_id,omitempty"`
	Text       string   `json:"text"`
	Hours      *float64 `json:"hours,omitempty"` // trajanje, kad se bilježi

	// Nalog: rok i stanje
	DueDate *time.Time `json:"due_date,omitempty"`
	Status  string     `json:"status,omitempty"` // TaskStatus*

	// HappenedAt je kad se dogodilo, CreatedAt kad je upisano. U dnevniku COP-a
	// to nije isto: u 07:15 se upisuje vodostaj od 07:00, i oba su vremena
	// dokazna. Prazno znači da se zna samo dan.
	HappenedAt *time.Time `json:"happened_at,omitempty"`

	// Podrucje je na koje se branjeno područje zapis odnosi, kad se odnosi
	// na jedno; prazno je cijeli sektor. Dnevnik COP-a vodi se po centru, pa
	// se iz zapisa vidi koja su područja u igri — i po njima se dnevnik može
	// i čitati: što se događalo na jednom području kroz obranu.
	Podrucje *int `json:"podrucje,omitempty"`

	// ReportedBy je tko je javio, kad to nije onaj tko upisuje: "Sa porte",
	// "Javorović iz Glavnog centra". Odgovornost za sadržaj je njegova, za
	// zapis onoga tko je upisao.
	ReportedBy string `json:"reported_by,omitempty"`

	ParentID string `json:"parent_id,omitempty"` // odgovor na drugi upis

	// UlogaDavatelja je naziv uloge onoga tko je dao nalog, u trenutku
	// upisa: u obrani nalog u dnevnik A.02 pišu i rukovoditelji dionica i
	// uprava, pa se uz ime vidi i po kojoj dužnosti (Odluke (22. 11. 2026.)).
	UlogaDavatelja string `json:"uloga_davatelja,omitempty"`

	// Primljeni nalog (Odluke (22. 11. 2026.)): u obrani izvođač u svoj
	// dnevnik A.02 upisuje nalog koji mu je rečen, s dionicom (SectionCode),
	// vremenom (HappenedAt) i onim tko ga je dao. Davatelj izabran s popisa
	// osoba s dužnošću u obrani sektora ima račun (DavateljID), ime
	// (Davatelj) i ulogu (UlogaDavatelja); kad ga na popisu nema, upisuje se
	// samo ime. Izabrani davatelj nalog potvrđuje ili javlja da nije tako
	// rečeno (Odgovor), uz napomenu što je rečeno.
	DavateljID      string     `json:"davatelj_id,omitempty"`
	Davatelj        string     `json:"davatelj,omitempty"`
	Odgovor         string     `json:"odgovor,omitempty"`
	OdgovorNapomena string     `json:"odgovor_napomena,omitempty"`
	OdgovorAt       *time.Time `json:"odgovor_at,omitempty"`

	Voided     bool   `json:"voided"`
	VoidReason string `json:"void_reason,omitempty"`
	VoidedBy   string `json:"voided_by,omitempty"`

	UserID    string    `json:"user_id"`
	UserName  string    `json:"user_name"` // ime u trenutku upisa, da list ostane čitljiv i bez imenika
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Izvedeno pri čitanju
	LocationName string `json:"-"`
	WorkItemText string `json:"-"`
	WorkItemNo   string `json:"-"`
	// UpisaoPoDezurstvu je tko je upisao po zaključku iz zapisa o dežurstvu,
	// u prijepisu gdje uvez nema potpisa uz redak; nije podatak iz uveza
	UpisaoPoDezurstvu string `json:"-"`
}

// Strana upisa: izvođač popunjava list, a za nadzor (ovlaštenik,
// rukovoditelj) na svakom listu ostaje prostor, kao na tiskanom obrascu
const (
	EntrySideContractor = "IZVOĐAČ"
	EntrySideSupervisor = "NADZOR"
)

// ZaPodrucje javlja je li zapis vezan na jedno branjeno područje
func (e JournalEntry) ZaPodrucje() bool { return e.Podrucje != nil && *e.Podrucje > 0 }

// PodrucjeID je broj područja, 0 za cijeli sektor — za usporedbu u predlošku
func (e JournalEntry) PodrucjeID() int {
	if e.ZaPodrucje() {
		return *e.Podrucje
	}
	return 0
}

// IsSupervisor govori je li upis od nadzora
func (e JournalEntry) IsSupervisor() bool { return e.Side == EntrySideSupervisor }

// Vrste upisa
const (
	EntryKindWork   = "RAD"      // rad izvođača
	EntryKindNote   = "NAPOMENA" // napomena bilo koga
	EntryKindTask   = "NALOG"    // nalog izvođaču s rokom
	EntryKindReview = "OCJENA"   // ocjena izvedenog od nadzora

	// Vrste iz dnevnika COP-a. Dežurstvo se upisuje na početku i kraju smjene,
	// dojava nosi ono što je netko javio, obavijest ono što je stiglo odozgo.
	EntryKindDuty   = "DEZURSTVO"
	EntryKindReport = "DOJAVA"
	EntryKindNotice = "OBAVIJEST"
)

// EntryKindsCOP su vrste upisa u dnevniku dežurstva, redom kojim ih obrazac
// nudi. Građevinske vrste ondje nemaju smisla, kao ni ove u dnevniku usluge.
var EntryKindsCOP = []string{EntryKindReport, EntryKindNotice, EntryKindNote, EntryKindDuty}

// EntryKinds su vrste upisa redom kojim ih obrazac nudi
var EntryKinds = []string{EntryKindWork, EntryKindNote, EntryKindTask, EntryKindReview}

// EntryKindLabel vraća vrstu upisa za prikaz
func EntryKindLabel(kind string) string {
	switch kind {
	case EntryKindWork:
		return "Rad"
	case EntryKindNote:
		return "Napomena"
	case EntryKindDuty:
		return "Dežurstvo"
	case EntryKindReport:
		return "Dojava"
	case EntryKindNotice:
		return "Obavijest"
	case EntryKindTask:
		return "Nalog"
	case EntryKindReview:
		return "Ocjena"
	}
	return kind
}

// KindLabel vraća vrstu upisa za prikaz; nalog koji je upisao izvođač je
// primljeni nalog
func (e JournalEntry) KindLabel() string {
	if e.Primljen() {
		return "Primljeni nalog"
	}
	return EntryKindLabel(e.Kind)
}

// Stanja naloga
const (
	TaskOpen      = "OTVOREN"
	TaskDone      = "IZVEDEN"
	TaskCancelled = "OTKAZAN"
)

// TaskStatusLabel vraća stanje naloga za prikaz
func TaskStatusLabel(s string) string {
	switch s {
	case TaskOpen:
		return "otvoren"
	case TaskDone:
		return "izveden"
	case TaskCancelled:
		return "otkazan"
	}
	return s
}

// StatusLabel vraća stanje naloga za prikaz
func (e JournalEntry) StatusLabel() string { return TaskStatusLabel(e.Status) }

// IsTask govori je li upis nalog
func (e JournalEntry) IsTask() bool { return e.Kind == EntryKindTask }

// DaoNalog je tko je dao nalog, s ulogom kad je zapisana: „Pero Perić,
// rukovoditelj dionice”. Primljeni nalog dao je davatelj, a ne izvođač koji
// ga je upisao.
func (e JournalEntry) DaoNalog() string {
	ime := e.UserName
	if e.Primljen() {
		ime = e.Davatelj
	}
	if e.UlogaDavatelja == "" {
		return ime
	}
	r := []rune(e.UlogaDavatelja)
	return ime + ", " + strings.ToLower(string(r[:1])) + string(r[1:])
}

// Odgovori davatelja na primljeni nalog
const (
	OdgovorPotvrden = "POTVRDIO"
	OdgovorNijeTako = "NIJE_TAKO"
)

// Primljen govori je li upis primljeni nalog: nalog koji je upisao izvođač
func (e JournalEntry) Primljen() bool { return e.IsTask() && e.Side == EntrySideContractor }

// CekaOdgovor govori čeka li primljeni nalog odgovor davatelja izabranog s
// popisa
func (e JournalEntry) CekaOdgovor() bool {
	return e.Primljen() && !e.Voided && e.DavateljID != "" && e.Odgovor == ""
}

// OdgovorLabel vraća odgovor davatelja za prikaz; prazno dok ga nema
func (e JournalEntry) OdgovorLabel() string {
	switch e.Odgovor {
	case OdgovorPotvrden:
		return "davatelj je potvrdio nalog"
	case OdgovorNijeTako:
		return "davatelj javlja da nije tako rečeno"
	}
	return ""
}

// NalogIzvodjacu je nalog iz dnevnika usluge s firmom i područjem
// dnevnika, za popise izvan dnevnika (Naslovna, stranica dionice)
type NalogIzvodjacu struct {
	JournalEntry
	Firma    string // izvođač s naslovnice dnevnika
	Podrucje int
}

// IsOverdue govori je li rok naloga prošao, a nalog je još otvoren.
// Dan roka i današnji dan uspoređuju se po zagrebačkom vremenu, pa nalog
// kasni tek dan poslije roka.
func (e JournalEntry) IsOverdue(now time.Time) bool {
	if !e.IsTask() || e.Status != TaskOpen || e.DueDate == nil {
		return false
	}
	return e.DueDate.In(Zagreb).Format("2006-01-02") < now.In(Zagreb).Format("2006-01-02")
}

// Where slaže lokaciju i dio u jedan redak
func (e JournalEntry) Where() string {
	loc := e.LocationName
	if loc == "" {
		loc = e.SectionCode
	}
	if e.Place == "" {
		return loc
	}
	if loc == "" {
		return e.Place
	}
	return loc + " · " + e.Place
}

// What vraća opis rada: stavku kad je vezana, inače tekst
func (e JournalEntry) What() string {
	if e.WorkItemText != "" && e.Text == "" {
		return e.WorkItemText
	}
	return e.Text
}
