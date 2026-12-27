package pomocnik

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gocop/internal/models"
	"gocop/internal/repository"
)

// pozoviJSON izvodi alat i vraća odgovor kao JSON, ili grešku alata
func pozoviJSON(t *testing.T, s *Servis, k Korisnik, alat, ulaz string) (string, error) {
	t.Helper()
	rez, err := s.Pozovi(context.Background(), k, alat, json.RawMessage(ulaz), "proba")
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(rez)
	if err != nil {
		t.Fatal(err)
	}
	return string(b), nil
}

var imenaRegistara = []string{"list_sections", "get_section", "list_structures", "get_structure", "get_defense_status",
	"list_events", "list_watercourses", "list_areas"}

// Alati registara su u Registrima, a Događanja u Dokumentima: vodočuvar ih
// ne vidi i ne zove, osim stanja obrane koje vidi svatko; preglednik vidi
// registre bez Događanja, a rukovoditelj područja sve.
func TestAlatiRegistaraPoModulima(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	ctx := context.Background()
	for _, slucaj := range []struct {
		k      Korisnik
		vidi   []string
		nevidi []string
	}{
		{korisnik("vodocuvar", false, vodocuvar()), []string{"get_defense_status"},
			slices.DeleteFunc(slices.Clone(imenaRegistara), func(a string) bool { return a == "get_defense_status" })},
		{korisnik("preglednik", false, preglednikSektora()), imenaRegistara[:5], []string{"list_events"}},
		{korisnik("rukovoditelj", false, rukovoditeljPodrucja()), imenaRegistara, nil},
	} {
		alati, err := s.Alati(ctx, slucaj.k)
		if err != nil {
			t.Fatal(err)
		}
		var imena []string
		for _, a := range alati {
			imena = append(imena, a.Ime)
		}
		for _, a := range slucaj.vidi {
			if !slices.Contains(imena, a) {
				t.Errorf("%s ne vidi %s: %v", slucaj.k.User.Username, a, imena)
			}
		}
		for _, a := range slucaj.nevidi {
			if slices.Contains(imena, a) {
				t.Errorf("%s vidi %s", slucaj.k.User.Username, a)
			}
			if _, err := s.Pozovi(ctx, slucaj.k, a, nil, "proba"); !errors.Is(err, ErrAlatNedostupan) {
				t.Errorf("%s pozvao %s: %v", slucaj.k.User.Username, a, err)
			}
		}
	}
}

func TestListSectionsIGetSection(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())

	sve := pozovi[OdgovorDionica](t, s, k, "list_sections", `{}`)
	if sve.Total != 3 {
		t.Fatalf("dionice: %+v", sve)
	}
	podrucje := pozovi[OdgovorDionica](t, s, k, "list_sections", `{"sector":"p","area":91}`)
	if podrucje.Total != 2 || podrucje.Sections[0].AreaID != 91 {
		t.Errorf("dionice BP 91: %+v", podrucje)
	}
	if d := pozovi[OdgovorDionica](t, s, k, "list_sections", `{"query":"Brdska"}`); d.Total != 1 || d.Sections[0].Code != "P.92.1" {
		t.Errorf("pretraga: %+v", d)
	}
	// po imenu branjenog područja, a obala riječima samo kad je upisana
	if d := pozovi[OdgovorDionica](t, s, k, "list_sections", `{"query":"mali sliv ravnica"}`); d.Total != 2 ||
		d.Sections[0].Bank != "lijeva obala" || d.Sections[1].Bank != "" {
		t.Errorf("po području: %+v", d)
	}

	d := pozovi[DionicaJa](t, s, k, "get_section", `{"section":" p.91.1 "}`)
	if d.Code != "P.91.1" || d.Notes != "probna dionica" || len(d.Parts) != 1 || d.Page != "/sections/P.91.1" {
		t.Fatalf("dionica: %+v", d)
	}
	p := d.Parts[0]
	if p.Water != "rijeka Ravna" || p.Bank != "L" || p.Extent != "od sela do ušća" || p.Range == "" {
		t.Errorf("poddionica: %+v", p)
	}
	if len(p.Stations) != 1 || p.Stations[0].Code != "p-ravnica" || len(p.Stations[0].Thresholds) != 4 ||
		*p.Stations[0].Thresholds[1].Cm != 400 || p.Stations[0].Thresholds[3].Raw != "po odluci" {
		t.Errorf("letve dionice: %+v", p.Stations)
	}
	if len(p.Criteria) != 1 || p.Criteria[0].Regular != "+400" {
		t.Errorf("vodomjeri iz dokumentacije: %+v", p.Criteria)
	}
	if len(p.Objects) != 2 || p.Objects[0].StructureID != o.ustava.ID.String() || p.Objects[0].Kind != "ustava" ||
		p.Objects[1].StructureID != "" || p.Objects[1].Name != "most na cesti" {
		t.Errorf("objekti: %+v", p.Objects)
	}
	if len(p.Embankments) != 1 || p.Embankments[0].Name != "Nasip Ravnica" || *p.Embankments[0].LengthKm != 2.5 {
		t.Errorf("nasipi: %+v", p.Embankments)
	}
	if strings.Join(p.Territory, "|") != "Selo (Ravnica, Probna)|Općina Ravnica (Probna)" || len(d.Territory) != 2 {
		t.Errorf("naselja: %v / %v", p.Territory, d.Territory)
	}

	if _, err := pozoviJSON(t, s, k, "get_section", `{"section":"P.99.9"}`); !errors.Is(err, ErrNemaDionice) {
		t.Errorf("nepoznata dionica: %v", err)
	}
	if _, err := pozoviJSON(t, s, k, "get_section", `{"section":" "}`); err == nil {
		t.Error("prazna dionica prošla")
	}
}

// Zaduženi djelatnici stoje bez telefona i e-pošte
func TestGetSectionZaduzeni(t *testing.T) {
	o := novaOkolinaRegistara(t)
	p, a := "P", 91
	u := &models.User{Username: "ivic", FullName: "Ivo Ivić", PasswordHash: "x", IsActive: true, MobilePhone: "000-111", Email: "ivic@primjer.test"}
	if err := repositoryKorisnika(o).CreateUser(u, &models.Duty{Title: "Vodočuvar dionice P.91.1", Role: models.RoleWaterGuard,
		ScopeType: models.ScopeSection, SectorID: &p, AreaID: &a, SectionCodes: "P.91.1", IsActive: true, IsPrimary: true}); err != nil {
		t.Fatal(err)
	}
	b, err := pozoviJSON(t, o.servisPomocnika(t), korisnik("preglednik", false, preglednikSektora()), "get_section", `{"section":"P.91.1"}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b, "Ivo Ivić") || strings.Contains(b, "000-111") || strings.Contains(b, "ivic@primjer.test") {
		t.Errorf("zaduženi: %s", b)
	}
}

func TestListStructures(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())

	zadano := pozovi[OdgovorObjekata](t, s, k, "list_structures", `{}`)
	if zadano.Total != 3 {
		t.Fatalf("crpne stanice i ustave: %+v", zadano)
	}
	// zbroj po vrsti odgovara broju stavki
	if po := zadano.TotalByKind; len(po) != 2 || po["ustava"] != 2 || po["crpna stanica"] != 1 {
		t.Errorf("po vrsti: %v", po)
	}
	// BP 91 vidi svoju ustavu i crpnu stanicu BP 92 koju prati
	bp91 := pozovi[OdgovorObjekata](t, s, k, "list_structures", `{"area":91}`)
	var imena []string
	for _, x := range bp91.Structures {
		imena = append(imena, x.Name)
	}
	if strings.Join(imena, "|") != "CS Brdo|Ustava Ravnica" {
		t.Errorf("objekti BP 91: %v", imena)
	}
	cs := bp91.Structures[0]
	if cs.AreaID != 92 || !slices.Contains(cs.FollowedBy, 91) || cs.Kind != "crpna stanica" {
		t.Errorf("crpna stanica: %+v", cs)
	}
	if n := pozovi[OdgovorObjekata](t, s, k, "list_structures", `{"kind":"nasip","query":"dvojnik"}`); n.Total != 2 ||
		len(n.TotalByKind) != 1 || n.TotalByKind[n.Structures[0].Kind] != 2 {
		t.Errorf("nasipi: %+v", n)
	}
	if _, err := pozoviJSON(t, s, k, "list_structures", `{"kind":"tvrđava"}`); err == nil {
		t.Error("nepoznata vrsta prošla")
	}
}

func TestGetStructureUstava(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())

	u := pozovi[ObjektJa](t, s, k, "get_structure", `{"structure":"p-ustava-ravnica"}`)
	if u.Name != "Ustava Ravnica" || u.Water != "p-ravna" || u.WaterOtherSide != "p-brdska" || !u.HasGate ||
		u.Operation != nil || u.ZeroDatum == nil || u.ZeroDatum.M != 90.5 || u.Notes != "probna ustava" {
		t.Fatalf("ustava: %+v", u)
	}
	if len(u.Gauges) != 2 || u.Gauges[0].Side != StranaUzvodna || u.Gauges[0].Code != "p-ravnica" ||
		u.Gauges[1].Side != StranaNizvodna || u.Gauges[1].Code != "p-brdo" || u.Gauges[1].Exists == nil || !*u.Gauges[1].Exists {
		t.Errorf("letve ustave: %+v", u.Gauges)
	}
	// vodostaji očitanja su s letava objekta
	if u.Readings == nil || len(u.Readings.Readings) != 1 {
		t.Fatalf("očitanja: %+v", u.Readings)
	}
	rd := u.Readings.Readings[0]
	if *rd.LevelCm != 310 || *rd.Level2Cm != 250 || rd.Gate != "otvorena 40 %" || rd.Source != IzvorRucno || rd.Observer != "vodočuvar" {
		t.Errorf("očitanje ustave: %+v", rd)
	}
	// starost najnovijeg očitanja kao u get_latest_readings
	if a, k := u.Readings.AgeHours, u.Readings.Stale; a == nil || *a != 2 || k == nil || *k {
		t.Errorf("starost očitanja ustave: %v %v", a, k)
	}
	na, err := o.ocitanja.List(context.Background(), readingFilterLetve(o.brdo.ID.String()))
	if err != nil || len(na) != 1 || na[0].PrekoObjekta == "" {
		t.Errorf("nizvodni vodostaj nije na letvi: %+v, %v", na, err)
	}

	// bez očitanja i s nulom očitanja
	if bez := pozovi[ObjektJa](t, s, k, "get_structure", `{"structure":"`+o.ustava.ID.String()+`","readings":0}`); bez.Readings == nil ||
		len(bez.Readings.Readings) != 0 || bez.Readings.AgeHours != nil || bez.Readings.Stale != nil {
		t.Errorf("nula očitanja, a bez njih ni starosti: %+v", bez.Readings)
	}
	// ustava u sklopu crpne stanice
	sk := pozovi[ObjektJa](t, s, k, "get_structure", `{"structure":"Ustava Brdo"}`)
	if sk.InComplexOf == nil || sk.InComplexOf.Name != "CS Brdo" || sk.HasGate {
		t.Errorf("ustava u sklopu: %+v", sk)
	}
}

func TestGetStructureCrpnaStanica(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())

	cs := pozovi[ObjektJa](t, s, k, "get_structure", `{"structure":"cs brdo","readings":500}`)
	if cs.Operation == nil || cs.Operation.Pumps != 2 || *cs.Operation.StartCm != 120 || !cs.Operation.HasSiphon ||
		cs.Operation.Direction != "odvodnja" || !cs.HasGate || len(cs.ComplexSluices) != 1 {
		t.Fatalf("crpna stanica: %+v", cs)
	}
	if len(cs.Prate.Areas) != 1 || cs.Prate.Areas[0].Name != "Mali sliv Ravnica" || len(cs.Prate.Sectors) != 1 {
		t.Errorf("praćenje: %+v", cs.Prate)
	}
	if len(cs.Gauges) != 1 || cs.Gauges[0].Side != StranaUnutarnja || cs.Gauges[0].Name != "Kanal Brdo" || cs.Gauges[0].Exists == nil || !*cs.Gauges[0].Exists {
		t.Errorf("letva crpne stanice: %+v", cs.Gauges)
	}
	if rd := cs.Readings.Readings[0]; rd.State != "pokretanje" || len(rd.PumpHours) != 3 || *rd.PumpHours[1] != 3 {
		t.Errorf("očitanje crpne stanice: %+v", rd)
	}

	// sati četvrtog agregata i dalje idu iza prva tri, s praznim mjestom u sredini
	vise := ocitanjeObjekta(models.Reading{AgHours1: new(5), AgHoursDalje: []*int{nil, new(8)}})
	if len(vise.PumpHours) != 5 || vise.PumpHours[3] != nil || *vise.PumpHours[4] != 8 {
		t.Errorf("sati pet agregata: %v", vise.PumpHours)
	}

	// nasip se ne očitava; više nasipa istog naziva traži id
	if n := pozovi[ObjektJa](t, s, k, "get_structure", `{"structure":"p-nasip-dvojnik-1"}`); n.Readings != nil || len(n.Gauges) != 0 {
		t.Errorf("nasip: %+v", n)
	}
	if _, err := pozoviJSON(t, s, k, "get_structure", `{"structure":"Nasip Dvojnik"}`); err == nil || !strings.Contains(err.Error(), "Više objekata se zove") {
		t.Errorf("dva istog naziva: %v", err)
	}
	for _, ulaz := range []string{`{"structure":"nema-ga"}`, `{"structure":"` + uuid.NewString() + `"}`} {
		if _, err := pozoviJSON(t, s, k, "get_structure", ulaz); !errors.Is(err, ErrNemaObjekta) {
			t.Errorf("%s: %v", ulaz, err)
		}
	}
	if _, err := pozoviJSON(t, s, k, "get_structure", `{"structure":""}`); err == nil {
		t.Error("prazan objekt prošao")
	}

	// tko ne vidi Očitanja, ne dobiva očitanja objekta
	if err := o.moduli.SetRoleRule(context.Background(), &models.UserPermissions{IsGlobalAdmin: true}, models.RoleViewer,
		[]string{models.ModuleRegisters}); err != nil {
		t.Fatal(err)
	}
	if bez := pozovi[ObjektJa](t, s, k, "get_structure", `{"structure":"cs brdo"}`); bez.Readings != nil {
		t.Errorf("očitanja bez modula Očitanja: %+v", bez.Readings)
	}
}

func TestGetDefenseStatus(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("rukovoditelj", false, rukovoditeljPodrucja())

	sve := pozovi[OdgovorObrane](t, s, k, "get_defense_status", `{"sector":"P"}`)
	if sve.Total != 3 || sve.InDefense != 2 {
		t.Fatalf("stanje sektora: %+v", sve)
	}
	poSifri := map[string]StanjeDioniceJa{}
	for _, x := range sve.Sections {
		poSifri[x.Code] = x
	}
	if sve.Sections[2].Code != "P.92.1" {
		t.Errorf("dionice u obrani nisu prve: %+v", sve.Sections)
	}
	// P.91.1: redovna obrana iz akta, pripremno u pozadini; poništen akt ne vrijedi
	d := poSifri["P.91.1"]
	if d.Phase != "Redovna obrana" || !d.InForce || !d.FromActs || len(d.Background) != 1 ||
		d.Background[0].Phase != "Pripremno stanje" || d.Since == nil || !d.Since.Equal(sadOcitanja.Add(-24*time.Hour)) {
		t.Errorf("P.91.1: %+v", d)
	}
	if d.Act == nil || d.Act.ID != "p-2" || d.Act.Number != "P-2/2026" || d.Act.CertifiedBy != "Ana Anić" || d.Act.CertifiedAt == nil {
		t.Errorf("akt P.91.1: %+v", d.Act)
	}
	// P.92.1: akt tek stupa na snagu
	if n := poSifri["P.92.1"]; n.InForce || n.Phase != BezObrane || !n.FromActs || len(n.Announced) != 1 || n.Announced[0].Phase != "Pripremno stanje" {
		t.Errorf("P.92.1: %+v", n)
	}
	// P.91.2: zatečena epizoda bez akata, s imenom onoga tko je proglasio
	if e := poSifri["P.91.2"]; !e.InForce || e.FromActs || e.DeclaredBy != "Pero Perić" || e.Phase != "Pripremno stanje" {
		t.Errorf("P.91.2: %+v", e)
	}
	if u := pozovi[OdgovorObrane](t, s, k, "get_defense_status", `{"area":91,"only_in_defense":true}`); u.Total != 2 || u.InDefense != 2 {
		t.Errorf("samo u obrani: %+v", u)
	}
}

func TestGetDefenseStatusPovijest(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	// preglednik ne vidi Dokumente, pa ni akt o proglašenju
	k := korisnik("preglednik", false, preglednikSektora())

	d := pozovi[OdgovorObrane](t, s, k, "get_defense_status", `{"section":"P.91.1"}`)
	if d.Total != 1 || d.Sections[0].Act != nil || !d.Sections[0].InForce {
		t.Fatalf("dionica: %+v", d)
	}
	pov := d.Sections[0].History
	if len(pov) != 1 || pov[0].DeclaredBy != "Pero Perić" || pov[0].EndedBy != "" || pov[0].Phase != "Redovna obrana" ||
		pov[0].Ongoing || pov[0].EndedAt == nil || pov[0].ThresholdAt == nil || *pov[0].PeakCm != 450 || pov[0].Basis == "" {
		t.Errorf("povijest zadnje godine: %+v", pov)
	}
	if sva := pozovi[OdgovorObrane](t, s, k, "get_defense_status", `{"section":"P.91.1","from":"2020-01-01","to":"2026-03-10"}`); len(sva.Sections[0].History) != 2 {
		t.Errorf("povijest od 2020.: %+v", sva.Sections[0].History)
	}
	if otv := pozovi[OdgovorObrane](t, s, k, "get_defense_status", `{"section":"P.91.2"}`); len(otv.Sections[0].History) != 1 || !otv.Sections[0].History[0].Ongoing {
		t.Errorf("otvorena epizoda: %+v", otv.Sections[0].History)
	}
	if dio := pozovi[OdgovorObrane](t, s, k, "get_defense_status", `{"section":"P.92.1","only_in_defense":true}`); dio.Total != 1 || dio.InDefense != 0 {
		t.Errorf("dionica izvan obrane uz only_in_defense: %+v", dio)
	}
	for _, ulaz := range []string{`{"section":"P.91.1","to":"jučer"}`, `{"section":"P.99.9"}`} {
		if _, err := pozoviJSON(t, s, k, "get_defense_status", ulaz); err == nil {
			t.Errorf("%s prošlo", ulaz)
		}
	}
}

func TestListEvents(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("rukovoditelj", false, rukovoditeljPodrucja())

	sve := pozovi[OdgovorDogadjanja](t, s, k, "list_events", `{}`)
	if sve.Total == 0 || len(sve.Modules) != len(idModulaZida()) {
		t.Fatalf("događanja: %+v", sve)
	}
	obrana := pozovi[OdgovorDogadjanja](t, s, k, "list_events", `{"module":"obrana","sector":"p","limit":1}`)
	// total broji cijelo razdoblje, ne samo ovu stranicu
	if obrana.Total != 3 || obrana.TotalAtLeast || len(obrana.Events) != 1 || obrana.Events[0].Module != "Obrana" || obrana.Next == "" {
		t.Fatalf("obrana: %+v", obrana)
	}
	dalje := pozovi[OdgovorDogadjanja](t, s, k, "list_events", `{"module":"obrana","limit":500,"before":"`+obrana.Next+`"}`)
	if dalje.Total != 3 || len(dalje.Events) != 2 {
		t.Errorf("starija obrana: %+v", dalje)
	}
	if danas := pozovi[OdgovorDogadjanja](t, s, k, "list_events", `{"from":"2000-01-01","to":"2000-01-02"}`); danas.Total != 0 {
		t.Errorf("davno razdoblje: %+v", danas)
	}
	for _, ulaz := range []string{`{"module":"nepoznat"}`, `{"from":"jučer"}`, `{"to":"sutra"}`} {
		if _, err := pozoviJSON(t, s, k, "list_events", ulaz); err == nil {
			t.Errorf("%s prošlo", ulaz)
		}
	}

	// rukovoditelj kojem je administrator sakrio Djelatnike ne vidi taj modul zida
	if err := o.moduli.SetRoleRule(context.Background(), &models.UserPermissions{IsGlobalAdmin: true}, models.RoleAreaLeader,
		[]string{models.ModuleJournals, models.ModuleRegisters}); err != nil {
		t.Fatal(err)
	}
	if _, err := pozoviJSON(t, s, k, "list_events", `{"module":"djelatnici"}`); err == nil {
		t.Error("skriven modul zida prošao")
	}
	if m := pozovi[OdgovorDogadjanja](t, s, k, "list_events", `{"limit":1}`); slices.ContainsFunc(m.Modules, func(x ModulZidaJa) bool { return x.ID == "djelatnici" }) {
		t.Errorf("moduli zida: %+v", m.Modules)
	}
}

func TestListWatercoursesIAreas(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())

	v := pozovi[OdgovorVoda](t, s, k, "list_watercourses", `{"query":"rav"}`)
	if v.Total != 1 || v.Watercourses[0].Code != "p-ravna" || v.Watercourses[0].Order != "I" || v.Watercourses[0].Page != "/watercourses/p-ravna" {
		t.Errorf("vode: %+v", v)
	}
	if v := pozovi[OdgovorVoda](t, s, k, "list_watercourses", `{"category":"PROBNE VODE","only_used":true}`); v.Total != 1 {
		t.Errorf("korištene vode kategorije: %+v", v)
	}
	upisiRukovodstvo(t, o)
	u := pozovi[OdgovorUstroja](t, s, k, "list_areas", `{"sector":" p "}`)
	if len(u.Sectors) != 1 || u.Sectors[0].Center != "COP Ravnica" || len(u.Sectors[0].Areas) != 2 || u.Sectors[0].Areas[1].Office != "VGI Brdo" ||
		u.TotalSectors != 1 || u.TotalAreas != 2 {
		t.Errorf("ustroj: %+v", u)
	}
	// uz područje rukovoditelj pa zamjenik; istekla dužnost i vodočuvar ne
	if r := u.Sectors[0].Areas[0].Leaders; len(r) != 2 || r[0].FullName != "Ana Anić" || r[0].Duty != "Rukovoditeljica obrane BP 91" ||
		r[1].FullName != "Bruno Brdić" || r[1].Role == r[0].Role {
		t.Errorf("rukovodstvo područja 91: %+v", r)
	}
	if r := u.Sectors[0].Areas[1].Leaders; r != nil {
		t.Errorf("područje 92 bez važećeg rukovodstva: %+v", r)
	}
	if u := pozovi[OdgovorUstroja](t, s, k, "list_areas", `{"sector":"Q"}`); len(u.Sectors) != 0 || u.TotalSectors != 0 || u.TotalAreas != 0 {
		t.Errorf("nepoznat sektor: %+v", u)
	}
}

// list_watercourses sa sektorom: vode s dionicom ili letvom u sektoru.
// Tiha nema dionicu, ali ima letvu koju prati sektor Q.
func TestListWatercoursesSektor(t *testing.T) {
	o := novaOkolinaRegistara(t)
	ctx := context.Background()
	tiha := models.Watercourse{Code: "p-tiha", Name: "Tiha", Kind: "potok"}
	if err := repository.NewWatercourseRepository(o.baza, o.knjiga).CreateWatercourse(ctx, &tiha); err != nil {
		t.Fatal(err)
	}
	o.postaja(t, repository.NewStationRepository(o.baza, o.knjiga), models.Station{Code: "p-tiha", Name: "Tiha",
		Watercourse: "Tiha", WatercourseCode: "p-tiha", PrateSektori: []string{"Q"}})
	s := o.servisPomocnika(t)
	k := korisnik("preglednik", false, preglednikSektora())
	sifre := func(ulaz string) string {
		t.Helper()
		var out []string
		v := pozovi[OdgovorVoda](t, s, k, "list_watercourses", ulaz)
		for _, w := range v.Watercourses {
			out = append(out, w.Code)
		}
		if v.Total != len(out) {
			t.Errorf("%s: total %d, voda %d", ulaz, v.Total, len(out))
		}
		slices.Sort(out)
		return strings.Join(out, ",")
	}
	for ulaz, treba := range map[string]string{
		`{"sector":"P"}`:               "p-brdska,p-ravna",
		`{"sector":" q "}`:             "p-tiha",
		`{"sector":"Z"}`:               "",
		`{"sector":"P","query":"rav"}`: "p-ravna",
		`{}`:                           "p-brdska,p-ravna,p-tiha",
	} {
		if got := sifre(ulaz); got != treba {
			t.Errorf("%s: %q, treba %q", ulaz, got, treba)
		}
	}
}

// letveSGreskom ruše popis letava ili njihov doseg
type letveSGreskom struct {
	lazneLetveRegistra
	popis, doseg error
}

func (l letveSGreskom) ListStations(context.Context, string, string, string, bool) ([]models.Station, error) {
	return nil, l.popis
}
func (l letveSGreskom) StationScopes(context.Context) (map[string][]string, map[string][]int, error) {
	return nil, nil, l.doseg
}

// Greška dionica ili letava pri filtru sektora vraća se kao greška alata
func TestListWatercoursesSektorGreske(t *testing.T) {
	ctx := context.Background()
	ulaz := json.RawMessage(`{"sector":"P"}`)
	for ime, iz := range map[string]IzvoriRegistara{
		"dionice": {Vode: lazniRegistri{}, Dionice: lazniRegistri{popisDio: errIzmisljena}},
		"letve":   {Vode: lazniRegistri{}, Dionice: lazniRegistri{}, Letve: letveSGreskom{popis: errIzmisljena}},
		"doseg":   {Vode: lazniRegistri{}, Dionice: lazniRegistri{}, Letve: letveSGreskom{doseg: errIzmisljena}},
	} {
		if _, err := iz.listWatercourses(ctx, Korisnik{}, ulaz); err == nil {
			t.Errorf("%s: greška se izgubila", ime)
		}
	}
}

// Kriv ulaz svakog alata javlja grešku
func TestAlatiRegistaraKrivUlaz(t *testing.T) {
	o := novaOkolinaRegistara(t)
	s := o.servisPomocnika(t)
	k := korisnik("rukovoditelj", false, rukovoditeljPodrucja())
	for _, a := range imenaRegistara {
		if _, err := pozoviJSON(t, s, k, a, `"nije objekt"`); err == nil {
			t.Errorf("%s s krivim ulazom prošao", a)
		}
	}
}

// upisiRukovodstvo: izmišljeni rukovoditelj i zamjenik područja 91, istekli
// rukovoditelj područja 92 i vodočuvar područja 91
func upisiRukovodstvo(t *testing.T, o *okolinaRegistara) {
	t.Helper()
	ljudi := repository.NewUserRepository(o.baza, o.knjiga)
	jucer := time.Now().Add(-24 * time.Hour)
	for _, sl := range []struct {
		ime, korisnik, duznost string
		uloga                  models.Role
		podrucje               int
		istek                  *time.Time
	}{
		{"Bruno Brdić", "bbrdic", "Zamjenik rukovoditeljice BP 91", models.RoleAreaDeputy, 91, nil},
		{"Ana Anić", "aanic", "Rukovoditeljica obrane BP 91", models.RoleAreaLeader, 91, nil},
		{"Ivo Istekli", "iistekli", "Rukovoditelj obrane BP 92", models.RoleAreaLeader, 92, &jucer},
		{"Vedran Vodić", "vvodic", "Vodočuvar", models.RoleWaterGuard, 91, nil},
	} {
		d := &models.Duty{ID: uuid.New(), Title: sl.duznost, Role: sl.uloga, SectorID: tekstPtr("P"), AreaID: brojPtr(sl.podrucje),
			IsActive: true, ExpiresAt: sl.istek}
		if err := ljudi.CreateUser(&models.User{ID: uuid.New(), Username: sl.korisnik, FullName: sl.ime, IsActive: true}, d); err != nil {
			t.Fatal(err)
		}
	}
}
