package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"gocop/internal/models"
)

// Nasip koji je na dionici, a u registru pripada drugom području, obrazac
// dionice nudi kao postojeći, pa spremanje ne upiše drugi istog naziva
func TestNasipDrugogPodrucjaOstajeNaDionici(t *testing.T) {
	o := novaOkolinaDionica(t)
	const nasip, tudji = "0f0e0d0c-0b0a-4900-8800-000000000001", "0f0e0d0c-0b0a-4900-8800-000000000002"
	for id, naziv := range map[string]string{nasip: "Nasip Preseljeni", tudji: "Nasip Nepovezani"} {
		if err := o.exec(`INSERT INTO structures (id, code, name, kind, sector_id, area_id, origin, created_at, updated_at)
			SELECT '` + id + `', 'nasip-` + id + `', '` + naziv + `', 'NASIP', sector_id, id, '', '2026-01-01', '2026-01-01' FROM areas WHERE id = 2`); err != nil {
			t.Fatal(err)
		}
	}
	forma := url.Values{"code": {"E.3.6"}, "area_id": {"3"}, "sector_id": {"E"},
		"parts_json": {`[{"bank":"L","watercourse_code":"rijeka-primjerica","embankments":[{"name":"Nasip Preseljeni","structure_id":"` + nasip + `","water_from":1,"water_to":2}]}]`}}
	if l := kamoVodiObrazac(t, o.h.HandleCreateSection, nil, o.peroOvl, forma); !strings.Contains(l, "success=") {
		t.Fatal(l)
	}
	html := o.zovi(o.h.ShowSectionForm, o.peroOvl, httptest.NewRequest(http.MethodGet, "/sections/E.3.6/edit", nil), map[string]string{"code": "E.3.6"}).Body.String()
	_, nasipi, _ := strings.Cut(html, "const EMBANKMENTS = [")
	nasipi, _, _ = strings.Cut(nasipi, "\n")
	if !strings.Contains(nasipi, nasip) || strings.Contains(nasipi, tudji) {
		t.Errorf("obrazac ne nudi nasip koji je na dionici, ili nudi tuđi: %s", nasipi)
	}
}

func TestDopuniNasipima(t *testing.T) {
	svoj := models.Structure{ID: uuid.New(), Kind: models.StructureKindEmbankment}
	nasip := models.Structure{ID: uuid.New(), Kind: models.StructureKindDam}
	objekt := models.Structure{ID: uuid.New(), Kind: models.StructureKindSluice}
	izvan := models.Structure{ID: uuid.New(), Kind: models.StructureKindEmbankment}
	got := dopuniNasipima([]models.Structure{svoj}, []models.Structure{svoj, nasip, objekt, izvan}, []string{svoj.ID.String(), nasip.ID.String(), objekt.ID.String()})
	if len(got) != 2 || got[0].ID != svoj.ID || got[1].ID != nasip.ID {
		t.Errorf("nasipi: %+v", got)
	}
}

// Izbornik nasipa u retku: spremljena veza ostaje odabrana i kad je nasip iz
// drugog područja ili ga registar više nema, a tuđi nasip se ne nudi
func TestIzbornikNasipaUNodeu(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta obrasca se ne izvodi")
	}
	const obrazac = "../../web/templates/section_form.html"
	kod := `
const SECTION = {area_id: 1};
let odabrano = 0; // izmjena dionice nema izbornika područja
const AREAS = {1: "Prvo", 2: "Drugo"}, selectedAreaID = () => odabrano;
const EMBANKMENTS = [{id: "a", name: "Domaći", area: 1, prate: [], kind: "nasip"}, {id: "b", name: "Preseljeni", area: 2, prate: [], kind: "nasip"}, {id: "c", name: "Tuđi", area: 2, prate: [], kind: "nasip"}];
const document = {createElement: () => ({})};
const izbor = (id, name, podrucje) => {
  odabrano = podrucje;
  const p = {embankment_choice: {opcije: [], appendChild(o) { this.opcije.push(o); }}, name: {value: name}, structure_id: {value: id}};
  fillEmbankmentChoices({querySelector: s => p[/=([a-z_]+)/.exec(s)[1]]});
  return [p.embankment_choice.opcije.slice(1, -1).map(o => o.textContent).join(), p.embankment_choice.value, p.structure_id.value, p.name.value, p.name.hidden];
};
function uPodrucju(` + dioDatoteke(t, obrazac, "function uPodrucju(", "function embankmentChoice(") + `
console.log(JSON.stringify([izbor("a", "Stari naziv", 0), izbor("b", "Naziv na dionici", 0), izbor("x", "Obrisani", 0), izbor("", "Sasvim novi", 0), izbor("", "", 1), izbor("b", "Preseljeni", 1), izbor("", "preseljeni", 1)], null, 1));`
	izlaz, err := exec.Command(node, "-e", kod).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	const svi = "Domaći · nasip,Preseljeni · nasip · Drugo,Tuđi · nasip · Drugo"
	zeli := [][]any{
		{svi, "a", "a", "Domaći", true},
		{svi, "b", "b", "Naziv na dionici", true},
		{svi + ",Obrisani · više nije među nasipima u registru", "x", "x", "Obrisani", true},
		{svi, "__new__", "", "Sasvim novi", false},
		{"Domaći · nasip", "", "", "", true},
		{"Domaći · nasip,Preseljeni · nasip · Drugo", "b", "b", "Preseljeni", true},
		{"Domaći · nasip", "__new__", "", "preseljeni", false},
	}
	var got [][]any
	if err := json.Unmarshal(izlaz, &got); err != nil || !reflect.DeepEqual(got, zeli) {
		t.Errorf("%v\n%v\nželim\n%v", err, got, zeli)
	}
}
