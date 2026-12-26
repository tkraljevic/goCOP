package web

import (
	"context"
	"net/http"
	"net/url"
	"testing"

	"gocop/internal/models"
	"gocop/internal/repository"
)

func TestHandleSavePrometZanemarujeSkrivenaPolja(t *testing.T) {
	o := novaOkolinaSredstava(t)
	put := "/sredstva/skladista/" + o.sk.ID + "/promet"

	// Primka poslana sa zaostalim poljima terena, obrane i oštećenog mora proći
	// i ne smije ostati vezana uz obranu ni teren.
	_, veza := preusmjerenjeSredstava(t, o.zovi(t, upravaSredstava(), http.MethodPost, put, url.Values{
		"vrsta":        {models.PrometPrimka},
		"sredstvo":     {"lopata"},
		"kolicina":     {"12"},
		"osteceno":     {"pet"},
		"podrucje":     {"34"},
		"dionica":      {"NEPOSTOJI"},
		"objekt":       {"los-id"},
		"mjesto":       {"kod ustave"},
		"obrana":       {"obrana-1"},
		"na_skladiste": {"neko-skladiste"},
	}), "potvrda")

	redci, err := o.svc.Promet(context.Background(), repository.FiltarPrometa{VezaID: veza})
	if err != nil || len(redci) != 1 {
		t.Fatalf("promet primke: len=%d err=%v", len(redci), err)
	}
	r := redci[0]
	if r.JournalID != "" || r.AreaID != 0 || r.SectionCode != "" || r.StructureID != "" || r.Mjesto != "" {
		t.Errorf("primka je spremila skrivena polja terena/obrane: %+v", r)
	}
}

func TestPokaziPoljaOnemogucujeSkrivenaICuvaUpisano(t *testing.T) {
	skripta := dioDatoteke(t, "../../web/templates/promet_form.html", "<script>", "\npokaziPolja();")
	kod := `
var vrsta = 'IZDANO';
function polje(val) { return { value: val, disabled: false }; }
function dio(polja) {
  return { style: { display: '' }, querySelectorAll: function () { return polja; } };
}
var pOblik = polje('PUNJENO');
var pOsteceno = polje('5');
var pNaSk = polje('sk-2');
var pPostojece = polje('');
var pPodrucje = polje('34');
var pDionica = polje('B.34.1');
var pObjekt = polje('obj-1');
var pMjesto = polje('nasip');
var pObrana = polje('obr-1');
var elementi = {
  sredstvo: { selectedIndex: 0, options: [{ value: 'vrece', getAttribute: function (k) { return k === 'data-oblici' ? 'PRAZNO,PUNJENO' : (k === 'data-jed' ? 'kom' : '100 kom'); } }] },
  jed: { textContent: '' },
  'l-podrucje': { textContent: '' },
  'l-preuzeo': { textContent: '' },
  'p-stoji': { hidden: true, querySelector: function () { return { textContent: '' }; } },
  'p-oblik': dio([pOblik]),
  'p-osteceno': dio([pOsteceno]),
  'p-teren': dio([pPostojece, pPodrucje, pDionica, pObjekt, pMjesto, pObrana]),
  'p-postojece': dio([pPostojece]),
  'p-na-skladiste': dio([pNaSk]),
};
var document = {
  getElementById: function (id) { return elementi[id]; },
  querySelector: function () { return { value: vrsta }; },
};
` + skripta + `
pokaziPolja();
console.log('IZDANO:' + [pPodrucje.disabled, pObrana.disabled, pOsteceno.disabled, pNaSk.disabled, pOblik.disabled].join(','));
vrsta = 'PRIMKA';
pokaziPolja();
console.log('PRIMKA:' + [pPodrucje.disabled, pObrana.disabled, pMjesto.disabled, pOsteceno.disabled, pNaSk.disabled, pOblik.disabled].join(','));
vrsta = 'IZDANO';
pokaziPolja();
console.log('NATRAG:' + [pPodrucje.disabled, pObrana.disabled, pPodrucje.value, pDionica.value, pMjesto.value, pObrana.value].join(','));
`
	usporediRetke(t, izvrsiSkriptu(t, kod), []string{
		"IZDANO:false,false,true,true,false",
		"PRIMKA:true,true,true,true,true,false",
		"NATRAG:false,false,34,B.34.1,nasip,obr-1",
	})
}
