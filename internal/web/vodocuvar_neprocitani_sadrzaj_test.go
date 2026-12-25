package web

import "testing"

// Kad se listovi vodočuvara ne daju pročitati, knjiga ne smije tvrditi da
// listova nema nego reći da nisu pročitani. Kad se sektori ne daju pročitati,
// izbor sektora ostaje na stranici s natpisom da nisu pročitani.
func TestKnjigaISektorKazuDaNisuProcitani(t *testing.T) {
	const (
		praznaKnjiga    = "Još nema listova:"
		knjigaBezLista  = "Dnevni listovi vodočuvara nisu pročitani, pa se ne zna ima li ih."
		sektorBezPopisa = "sektori nisu pročitani"
		putanja         = "/vodocuvar?sektor=P&podrucje=1"
	)
	o := novaOkolinaDnevnika(t)
	ocekuj(t, "listovi pročitani", o.stranica(t, o.rukovodi, putanja),
		[]string{praznaKnjiga, `<option value="P" title="Sektor P" selected>P</option>`},
		[]string{knjigaBezLista, sektorBezPopisa})

	o.preimenuj(t, "vodocuvarski_listovi")
	ocekuj(t, "listovi nepročitani", o.stranica(t, o.rukovodi, putanja),
		[]string{"Dnevni listovi vodočuvara nisu pročitani, pa ih u knjigama nema, ni onih koji čekaju ovjeru.", knjigaBezLista},
		[]string{praznaKnjiga})
	if _, err := o.baza.Exec(`ALTER TABLE vodocuvarski_listovi_nema RENAME TO vodocuvarski_listovi`); err != nil {
		t.Fatal(err)
	}

	o.preimenuj(t, "sectors")
	ocekuj(t, "sektori nepročitani", o.stranica(t, o.rukovodi, putanja),
		[]string{`name="sektor"`, `<option value="P" selected>` + sektorBezPopisa + `</option>`, `<option value="">svi sektori</option>`},
		[]string{`title="Sektor P"`})
}
