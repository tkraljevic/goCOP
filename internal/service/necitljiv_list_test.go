package service

import (
	"strings"
	"testing"
	"time"

	"gocop/internal/models"
)

// Dnevni list kojem se dio ne da pročitati ne prima prijavu: objava se ne može
// ponoviti, pa staje prije nje, a prijava ostaje nacrt
func TestPrijavaSeNeObjavljujeNaNecitljivList(t *testing.T) {
	o := novaOkolinaPrijava(t)
	sad := time.Now()
	p := o.nacrt(t, sad, sad)
	if err := o.vs.repo.Save(t.Context(), &models.VodocuvarskiList{UserID: o.pero.ID.String(), Ime: "Pero Perić", Sektor: "P", AreaID: 1, Datum: sad, Broj: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`UPDATE vodocuvarski_listovi SET upisi = '[{"ost'`); err != nil {
		t.Fatal(err)
	}
	if _, _, err := o.objavi(p.ID); err == nil || !strings.HasPrefix(err.Error(), "prijava nije objavljena: dio dnevnog lista od ") {
		t.Errorf("objava na nečitljiv list: %v", err)
	}
	if p, err := o.repo.Get(t.Context(), p.ID); err != nil || p.Objavljena() {
		t.Errorf("prijava više nije nacrt: %+v %v", p, err)
	}
}

// Raniji nacrt kojem se dio ne da pročitati ne zaustavlja knjigu: ostaje bez
// broja, a list kasnijeg dana dobiva svoj
func TestNecitljivNacrtNeZaustavljaKnjigu(t *testing.T) {
	o := novaOkolinaVodocuvara(t)
	u := vdVodocuvar()
	o.naDan(vdDan(time.March, 10))
	if _, err := o.vs.Spremi(t.Context(), u, vdDan(time.March, 11), vdUnos("plan"), false); err != nil {
		t.Fatal(err)
	}
	if _, err := o.baza.Exec(`UPDATE vodocuvarski_listovi SET prilozi = '[{"ost'`); err != nil {
		t.Fatal(err)
	}
	o.naDan(vdDan(time.March, 12))
	if l, err := o.vs.Spremi(t.Context(), u, vdDan(time.March, 12), vdUnos("obilazak"), false); err != nil || l.Broj != 1 {
		t.Errorf("list kasnijeg dana: %+v %v", l, err)
	}
}
