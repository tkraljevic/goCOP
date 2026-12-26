package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gocop/internal/models"
)

// Tekst prepisan iz Plana mijenja se u obrascu dionice: opis poddionice,
// ugroženo područje, i uz nasip, te redci letava i uputa s pragovima.
func TestObrazacDioniceMijenjaTekstPlana(t *testing.T) {
	html := iscrtaj(t, "section_form.html", SectionPageData{
		CurrentUser: &models.User{FullName: "Provjera"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Section:     models.Section{Code: "E.3.7", AreaID: 3, SectorID: "E"},
		IsEdit:      true,
	})
	for predlozak, polja := range map[string][]string{
		"tpl-part": {`data-field="description"`, `data-field="ugrozeno_plana"`, "Dodaj redak iz Plana",
			"program pri spremanju pridruži dionici"},
		"tpl-emb":   {`data-plan="data"`, `data-plan="protected_text"`},
		"tpl-gauge": {`data-plan="station_name"`, `data-plan="prep_cm"`, `data-plan="regular_cm"`, `data-plan="emerg_cm"`, `data-plan="critical_cm"`, `data-plan="record_cm"`, `data-plan="notes"`},
	} {
		tpl := izmedju(html, `<template id="`+predlozak+`">`, "</template>")
		for _, polje := range polja {
			if !strings.Contains(tpl, polje) {
				t.Errorf("%s nema %s", predlozak, polje)
			}
		}
	}
}

// Redak koji nitko ne dira sprema se kakav je stigao, i kad ga polje od
// jednog retka ne prikaže cijelog; izmijenjen redak nosi novi tekst, a posve
// prazan otpada. Skripta se izvodi u Nodeu; bez Nodea test se preskače.
func TestRetciPlanaIzObrasca(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta obrasca se ne izvodi")
	}
	const obrazac = "../../web/templates/section_form.html"
	kod := "function tekstPlana(" + dioDatoteke(t, obrazac, "function tekstPlana(", "// addGauge dodaje") +
		"function retciPlana(" + dioDatoteke(t, obrazac, "function retciPlana(", "// Gumbi") + `
// polje od jednog retka, kao u pregledniku, izbaci prijelom retka
const polje = ime => ({ dataset: { plan: ime }, v: '', get value() { return this.v; }, set value(x) { this.v = x.replace(/\n/g, ''); } });
const redak = (naziv, prag) => {
  const p = [polje('station_name'), polje('prep_cm')];
  tekstPlana(p[0], naziv); tekstPlana(p[1], prag);
  return { p, querySelectorAll: () => p };
};
const redci = [redak('Prema Pravilniku akumulacije Prva', ''), redak(' Primjerovo ,\nkm 1+000', '+100'), redak('', '')];
redci[0].p[0].value = 'Prema Pravilniku akumulacije Druga ';
console.log(JSON.stringify(retciPlana({ querySelectorAll: () => redci })));
`
	skripta := filepath.Join(t.TempDir(), "obrazac.js")
	if err := os.WriteFile(skripta, []byte(kod), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, skripta).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	var redci []models.GaugeItem
	if err := json.Unmarshal(izlaz, &redci); err != nil {
		t.Fatalf("izlaz skripte: %s, %v", izlaz, err)
	}
	if len(redci) != 2 || redci[0].StationName != "Prema Pravilniku akumulacije Druga" ||
		redci[1].StationName != " Primjerovo ,\nkm 1+000" || redci[1].PrepCm != "+100" {
		t.Errorf("redci iz Plana: %+v", redci)
	}
}

// Ispravljen tekst iz Plana ostaje u zapisu dionice.
func TestIspravakTekstaPlanaSeSprema(t *testing.T) {
	o := novaOkolinaDionica(t)
	posalji := func(h http.HandlerFunc, naziv, podrucje string) {
		t.Helper()
		dijelovi := `[{"watercourse_code":"potok-primjer","protected_text":"` + podrucje + `","gauges":[{"station_name":"` + naziv + `","prep_cm":"100,20 m"}]}]`
		tijelo := url.Values{"code": {"E.3.7"}, "area_id": {"3"}, "sector_id": {"E"}, "parts_json": {dijelovi}}
		if w := o.zovi(h, o.peroOvl, obicniObrazac("/sections/update", tijelo.Encode()), nil); w.Code != http.StatusSeeOther {
			t.Fatalf("odgovor %d %s", w.Code, w.Body.String())
		}
	}
	posalji(o.h.HandleCreateSection, "Prema Pravilniku akumulacije Prva", "Prvo Selo")
	posalji(o.h.HandleUpdateSection, "Prema Pravilniku akumulacije Druga", "Drugo Selo")
	sec, err := o.h.sectionService.GetSectionWithDetails("E.3.7")
	if err != nil || sec == nil || len(sec.Parts) != 1 || len(sec.Parts[0].Gauges) != 1 {
		t.Fatalf("dionica: %+v, %v", sec, err)
	}
	if p := sec.Parts[0]; p.ProtectedText != "Drugo Selo" || p.Gauges[0].StationName != "Prema Pravilniku akumulacije Druga" || p.Gauges[0].PrepCm != "100,20 m" {
		t.Errorf("tekst iz Plana nije ispravljen: %+v", p)
	}
	// Ispražnjen tekst iz Plana sprema se prazno, bez praznih zapisa.
	prazni := `[{"watercourse_code":"potok-primjer","description":"","protected_text":"","embankments":[{"name":"Probni nasip","data":"","protected_text":""}]}]`
	tijelo := url.Values{"code": {"E.3.7"}, "area_id": {"3"}, "sector_id": {"E"}, "parts_json": {prazni}}
	if w := o.zovi(o.h.HandleUpdateSection, o.peroOvl, obicniObrazac("/sections/update", tijelo.Encode()), nil); w.Code != http.StatusSeeOther {
		t.Fatalf("spremanje praznog teksta Plana: %d %s", w.Code, w.Body.String())
	}
	sec2, err := o.h.sectionService.GetSectionWithDetails("E.3.7")
	if err != nil || sec2 == nil || len(sec2.Parts) != 1 || len(sec2.Parts[0].Embankments) != 1 {
		t.Fatalf("dionica nakon pražnjenja: %+v, %v", sec2, err)
	}
	if p := sec2.Parts[0]; p.Description != "" || p.ProtectedText != "" || p.Embankments[0].Data != "" || p.Embankments[0].ProtectedText != "" {
		t.Errorf("prazna polja Plana nisu ostala prazna: %+v %+v", p, p.Embankments[0])
	}
}

// Gumb „Dodaj tekst iz Plana” postoji uz poddionicu, ugroženo područje i
// nasip: pokazuje prazno polje kad ga nema, ispražnjeno polje ostaje vidljivo
// do odlaska sa stranice, prazno se sprema jednako kao bez polja, a skripte
// koje čitaju ta polja (collectParts, osvjeziPrijepis, upisanoUNasip,
// sloziPoddionice nakon greške) rade i za naknadno dodana polja.
func TestDodajTekstPlanaUObrascuDionice(t *testing.T) {
	html := iscrtaj(t, "section_form.html", SectionPageData{
		CurrentUser: &models.User{FullName: "Provjera"},
		Permissions: &models.UserPermissions{IsGlobalAdmin: true},
		Section:     models.Section{Code: "E.3.7", AreaID: 3, SectorID: "E"},
		IsEdit:      false,
	})
	tplPart := izmedju(html, `<template id="tpl-part">`, "</template>")
	for _, want := range []string{`data-role="dodaj-opis-plana"`, `data-role="dodaj-ugrozeno-plana"`, "Dodaj tekst iz Plana"} {
		if !strings.Contains(tplPart, want) {
			t.Errorf("tpl-part nema %q", want)
		}
	}
	tplEmb := izmedju(html, `<template id="tpl-emb">`, "</template>")
	for _, want := range []string{`data-role="dodaj-nasip-plana"`, `data-natpis="nasip-plana"`, "Dodaj tekst iz Plana"} {
		if !strings.Contains(tplEmb, want) {
			t.Errorf("tpl-emb nema %q", want)
		}
	}
	// Stil na mobitelu (375 px): gumbi u retku nasipa i poddionici imaju
	// width:auto / max-width:100% i prelamanje, da ne izlaze iz okvira.
	css, err := os.ReadFile("../../web/static/css/style.css")
	if err != nil {
		t.Fatal(err)
	}
	for _, pravilo := range []string{
		".emb-row [data-role=dodaj-nasip-plana] .btn",
		".part-edit [data-role^=dodaj-] .btn",
		"max-width: 100%",
	} {
		if !strings.Contains(string(css), pravilo) {
			t.Errorf("style.css nema %q", pravilo)
		}
	}
}

// Skripta gumbova „Dodaj tekst iz Plana” u Nodeu: provjerava nov obrazac,
// novu poddionicu, novi redak nasipa, naknadno dodavanje samo jednog polja uz
// nasip, upis tipkovnicom bez izlaska iz polja pa odmah slanje, pražnjenje
// polja (ostaje vidljivo do odlaska sa stranice, sprema se prazno, nakon
// ponovnog učitavanja opet ima gumb), osvjeziPrijepis, upisanoUNasip i
// vraćanje upisanog nakon greške.
func TestSkriptaDodajTekstPlanaUNodeu(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node nije dostupan; skripta obrasca se ne izvodi")
	}
	const obrazac = "../../web/templates/section_form.html"
	kod := "function natpisTekstaPlana(" + dioDatoteke(t, obrazac, "function natpisTekstaPlana(", "// otvoriTekstPlana otvara") +
		"\nfunction otvoriTekstPlana(" + dioDatoteke(t, obrazac, "function otvoriTekstPlana(", "// Otvorena je jedna poddionica") +
		"\nfunction partOf(btn) { return btn.closest ? btn.closest('.part-edit') : btn; }\n" +
		"function upisanoUNasip(" + dioDatoteke(t, obrazac, "function upisanoUNasip(", "function upisanoUObjekt(") + `
const greske = [];
const jednako = (sto, je, zeli) => {
  if (JSON.stringify(je) !== JSON.stringify(zeli)) greske.push(sto + ": " + JSON.stringify(je) + ", želim " + JSON.stringify(zeli));
};
// Mali DOM za poddionicu i redak nasipa kakav stvara section_form.html
function cvor(klase, atributi, djeca) {
  const c = { klase: klase || [], atributi: atributi || {}, djeca: djeca || [], dataset: {}, value: '', checked: false, hidden: false, fokusiran: false, parent: null,
    focus() { this.fokusiran = true; },
    matches(sel) {
      if (sel.startsWith('.')) return this.klase.includes(sel.slice(1));
      const m = /^\[([a-z-]+)(?:=([^\]]+))?\]$/.exec(sel);
      if (m) return m[2] === undefined ? (m[1] in this.atributi) : this.atributi[m[1]] === m[2];
      return sel === 'textarea' && this.klase.includes('textarea');
    },
    closest(sel) { for (let x = this; x; x = x.parent) if (x.matches(sel)) return x; return null; },
    querySelectorAll(sel) {
      const dijelovi = sel.trim().split(/\s+/);
      const out = [];
      const obidji = (n) => {
        for (const d of n.djeca) {
          if (dijelovi.length === 1 && d.matches(dijelovi[0])) out.push(d);
          else if (dijelovi.length === 2 && d.matches(dijelovi[1]) && d.parent && d.parent.closest(dijelovi[0])) out.push(d);
          obidji(d);
        }
      };
      obidji(this);
      return out;
    },
    querySelector(sel) { return this.querySelectorAll(sel)[0] || null; },
  };
  for (const d of c.djeca) d.parent = c;
  return c;
}
function gumbUnutar(role, uloge) {
  const btn = cvor(['btn'], {});
  const wrap = cvor([], { 'data-role': role }, [btn]);
  btn.klik = () => otvoriTekstPlana(btn, uloge);
  return { btn, wrap };
}
function noviNasip(e) {
  e = e || {};
  const taData = cvor(['textarea'], { 'data-plan': 'data' });
  const taProt = cvor(['textarea'], { 'data-plan': 'protected_text' });
  const bData = cvor(['redak-iz-plana'], { 'data-role': 'nasip-plana' }, [taData]);
  const bProt = cvor(['redak-iz-plana'], { 'data-role': 'nasip-ugrozeno-plana' }, [taProt]);
  const g = gumbUnutar('dodaj-nasip-plana', ['nasip-plana', 'nasip-ugrozeno-plana']);
  const ostala = ['water_from', 'water_to', 'emb_from', 'emb_to', 'length_km', 'ugrozeno_poddionice', 'embankment_choice']
    .map(f => cvor([], { 'data-field': f }));
  const row = cvor(['emb-row'], {}, [bData, bProt, g.wrap, ...ostala]);
  for (const [uloga, polje] of [['nasip-plana', 'data'], ['nasip-ugrozeno-plana', 'protected_text']]) {
    tekstPlana(row.querySelector('[data-plan=' + polje + ']'), e[polje]);
    row.querySelector('[data-role=' + uloga + ']').hidden = !e[polje];
  }
  row.querySelector('[data-role=dodaj-nasip-plana]').hidden = !!(e.data && e.protected_text);
  return { row, taData, taProt, bData, bProt, g };
}
function novaPoddionica(p) {
  p = p || {};
  const taDesc = cvor(['textarea'], { 'data-field': 'description' });
  const bDesc = cvor([], { 'data-role': 'opis-plana' }, [taDesc]);
  const gDesc = gumbUnutar('dodaj-opis-plana', ['opis-plana']);
  const taUgr = cvor(['textarea'], { 'data-field': 'ugrozeno_plana' });
  const bUgr = cvor([], { 'data-role': 'ugrozeno-plana' }, [taUgr]);
  const gUgr = gumbUnutar('dodaj-ugrozeno-plana', ['ugrozeno-plana']);
  const stPrep = cvor([], { 'data-role': 'st-prepis' });
  const terrPrep = cvor([], { 'data-role': 'terr-prepis' });
  const rowsGauge = cvor(['rows-gauge'], {});
  const embBox = cvor([], { 'data-role': 'emb-rows' }, []);
  const el = cvor(['part-edit'], {}, [bDesc, gDesc.wrap, bUgr, gUgr.wrap, stPrep, terrPrep, rowsGauge, embBox]);
  tekstPlana(taDesc, p.description);
  bDesc.hidden = !p.description;
  gDesc.wrap.hidden = !!p.description;
  tekstPlana(taUgr, p.protected_text);
  bUgr.hidden = !p.protected_text;
  gUgr.wrap.hidden = !!p.protected_text;
  const nasipi = [];
  for (const e of (p.embankments || [])) {
    const n = noviNasip(e);
    n.row.parent = embBox; embBox.djeca.push(n.row); nasipi.push(n);
  }
  osvjeziPrijepis(el);
  return { el, taDesc, bDesc, gDesc, taUgr, bUgr, gUgr, terrPrep, embBox, nasipi,
    dodajNasip(e) { const n = noviNasip(e); n.row.parent = embBox; embBox.djeca.push(n.row); nasipi.push(n); osvjeziPrijepis(el); return n; },
    spremi() {
      return {
        description: izTekstaPlana(taDesc),
        protected_text: izTekstaPlana(taUgr),
        embankments: nasipi.map(n => ({ data: izTekstaPlana(n.taData), protected_text: izTekstaPlana(n.taProt) })),
      };
    },
  };
}

// Gumb uz nasip kaže što dodaje
jednako("natpis gumba uz nasip", [{}, { data: "x" }, { protected_text: "y" }].map(natpisTekstaPlana),
  ["Dodaj tekst iz Plana", "Dodaj ugroženo područje iz Plana", "Dodaj nasip iz Plana"]);

// 1. Nov obrazac / nova poddionica bez teksta iz Plana: polja skrivena, gumbi vidljivi
const p1 = novaPoddionica({});
jednako("nova poddionica", [p1.bDesc.hidden, p1.gDesc.wrap.hidden, p1.bUgr.hidden, p1.gUgr.wrap.hidden, p1.terrPrep.hidden], [true, false, true, false, true]);

// 2. Klik na Dodaj tekst iz Plana otvara polje, skriva gumb i fokusira polje
p1.gDesc.btn.klik();
p1.gUgr.btn.klik();
jednako("nakon klika poddionica", [p1.bDesc.hidden, p1.gDesc.wrap.hidden, p1.taDesc.fokusiran, p1.bUgr.hidden, p1.gUgr.wrap.hidden, p1.taUgr.fokusiran], [false, true, true, false, true, true]);

// 3. Upis tipkovnicom bez izlaska iz polja (samo value + input) pa odmah slanje
p1.taDesc.value = "Desna obala iz Plana";
p1.taUgr.value = "Naselje Prvo";
osvjeziPrijepis(p1.el);
jednako("prijepis se pokaže za naknadno dodano ugroženo područje", p1.terrPrep.hidden, false);
const n1 = p1.dodajNasip();
jednako("novi redak nasipa", [n1.bData.hidden, n1.bProt.hidden, n1.g.wrap.hidden], [true, true, false]);
n1.g.btn.klik();
jednako("nasip nakon klika", [n1.bData.hidden, n1.bProt.hidden, n1.g.wrap.hidden, n1.taData.fokusiran], [false, false, true, true]);
n1.taData.value = "Nasip Prvi, l = 2 km";
n1.taProt.value = "Selo Donje";
jednako("upisanoUNasip vidi naknadni tekst Plana", upisanoUNasip(n1.row), "Nasip Prvi, l = 2 km");
const poslano = p1.spremi();
jednako("odmah slanje čuva sve upisano", poslano, {
  description: "Desna obala iz Plana",
  protected_text: "Naselje Prvo",
  embankments: [{ data: "Nasip Prvi, l = 2 km", protected_text: "Selo Donje" }],
});

// 4. Vraćanje upisanog nakon greške (sloziPoddionice iz parts_json)
const vraceno = novaPoddionica(poslano);
jednako("vraćanje nakon greške pokazuje polja i skriva gumbe",
  [vraceno.bDesc.hidden, vraceno.gDesc.wrap.hidden, vraceno.taDesc.value, vraceno.bUgr.hidden, vraceno.gUgr.wrap.hidden, vraceno.nasipi[0].bData.hidden, vraceno.nasipi[0].bProt.hidden, vraceno.nasipi[0].g.wrap.hidden],
  [false, true, "Desna obala iz Plana", false, true, false, false, true]);

// 5. Pražnjenje polja: ostaje vidljivo do odlaska sa stranice, sprema se prazno,
// a nakon spremanja (novi prikaz) opet se može otvoriti gumbom
vraceno.taDesc.value = "";
vraceno.taUgr.value = "   ";
vraceno.nasipi[0].taData.value = "";
vraceno.nasipi[0].taProt.value = "";
osvjeziPrijepis(vraceno.el);
const praznoPoslano = vraceno.spremi();
jednako("ispražnjena polja ostaju vidljiva", [vraceno.bDesc.hidden, vraceno.bUgr.hidden, vraceno.nasipi[0].bData.hidden, vraceno.nasipi[0].bProt.hidden], [false, false, false, false]);
jednako("ispražnjena polja se spremaju prazno", praznoPoslano, { description: "", protected_text: "", embankments: [{ data: "", protected_text: "" }] });
jednako("prazan redak nasipa ne blokira spremanje", upisanoUNasip(vraceno.nasipi[0].row), "");
const poslijeSpremanja = novaPoddionica(praznoPoslano);
jednako("nakon spremanja praznih polja opet stoje gumbi",
  [poslijeSpremanja.bDesc.hidden, poslijeSpremanja.gDesc.wrap.hidden, poslijeSpremanja.bUgr.hidden, poslijeSpremanja.gUgr.wrap.hidden, poslijeSpremanja.nasipi[0].bData.hidden, poslijeSpremanja.nasipi[0].bProt.hidden, poslijeSpremanja.nasipi[0].g.wrap.hidden],
  [true, false, true, false, true, true, false]);

// 6. Nasip koji ima samo jedno od dva polja Plana i dalje nudi gumb za drugo
const pola = novaPoddionica({ embankments: [{ data: "Stari opis nasipa", protected_text: "" }] });
jednako("nasip s jednim poljem nudi gumb za drugo", [pola.nasipi[0].bData.hidden, pola.nasipi[0].bProt.hidden, pola.nasipi[0].g.wrap.hidden], [false, true, false]);
pola.nasipi[0].g.btn.klik();
jednako("klik otvara i fokusira drugo polje", [pola.nasipi[0].bProt.hidden, pola.nasipi[0].taProt.fokusiran, pola.nasipi[0].g.wrap.hidden], [false, true, true]);
pola.nasipi[0].taProt.value = "Selo Gornje";
osvjeziPrijepis(pola.el);
jednako("prijepis se pokaže za naknadno dodano ugroženo područje uz nasip", pola.terrPrep.hidden, false);

console.log(greske.length ? greske.join("\n") : "sve u redu");
`
	skripta := filepath.Join(t.TempDir(), "dodaj_tekst_plana.js")
	if err := os.WriteFile(skripta, []byte(kod), 0o600); err != nil {
		t.Fatal(err)
	}
	izlaz, err := exec.Command(node, skripta).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, izlaz)
	}
	if s := strings.TrimSpace(string(izlaz)); s != "sve u redu" {
		t.Error(s)
	}
}
