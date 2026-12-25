package repository

import (
	"slices"
	"strings"
	"testing"
)

// Svaki strani ključ između zapisa koji putuju razmjenom mora imati pravilo
// brisanja (vezeNaRoditelje, apply_roditelji.go). Bez njega dijete koje drugi
// čvor upiše obrisanom roditelju opet čeka zauvijek, a čvor koji ga ima ne
// može obrisati roditelja, kao do 13. 10. 2026. Test čita strane ključeve iz
// sheme, pa novi strani ključ bez pravila ili bez obrazložene iznimke ruši
// test, a i zastarjela veza ili iznimka. Veza bez stranog ključa mora biti
// na popisu bezKljuca, s razlogom, a stupac mora postojati.
func TestStraniKljuceviImajuPraviloBrisanja(t *testing.T) {
	iznimke := map[string]string{
		"duties.assigned_by→users": "korisnik koji je dodijelio dužnost ne da se obrisati na izvoru: " +
			"strani ključ je bez kaskade, pa brisanje javi grešku; primljeno brisanje dužnost ostavi bez dodjelitelja (apply_dodjelitelj.go)",
		"section_stations.section_code→sections":    "kazalo dionice odlazi s dionicom (ON DELETE CASCADE)",
		"section_structures.section_code→sections":  "kazalo dionice odlazi s dionicom (ON DELETE CASCADE)",
		"section_territories.section_code→sections": "kazalo dionice odlazi s dionicom (ON DELETE CASCADE)",
		"section_stations.station_id→stations": "kazalo dionice odlazi s letvom (ON DELETE CASCADE), a vezu na " +
			"obrisanu letvu obnova kazala preskače (db.zivURegistru)",
		"section_structures.structure_id→structures": "kazalo dionice odlazi s objektom (ON DELETE CASCADE), a vezu " +
			"na obrisani objekt obnova kazala preskače (db.zivURegistru)",
	}
	bezKljuca := map[string]string{
		"dezurstva.journal_id→journals": "dežurstvo odlazi s dnevnikom (djecaDnevnika), a smije stići prije njega, " +
			"pa u shemi nema strani ključ",
	}
	poznati := PoznatiEntiteti()
	c := noviCvor(t, "ured")
	rows, err := c.db.Query(`SELECT m.name, p."from", p."table", p."to" FROM sqlite_master m
		JOIN pragma_foreign_key_list(m.name) p WHERE m.type = 'table' ORDER BY m.name, p."from"`)
	nuzno(t, err)
	defer rows.Close()
	uShemi := map[string]bool{}
	for rows.Next() {
		var dijete, stupac, roditelj, kljuc string
		nuzno(t, rows.Scan(&dijete, &stupac, &roditelj, &kljuc))
		if !slices.Contains(poznati, dijete) || !slices.Contains(poznati, roditelj) {
			continue
		}
		veza := dijete + "." + stupac + "→" + roditelj
		uShemi[veza] = true
		ima := slices.Contains(vezeNaRoditelje, vezaNaRoditelja{dijete, stupac, roditelj})
		if !ima && iznimke[veza] == "" {
			t.Errorf("strani ključ %s nema pravilo brisanja: dodaj ga u vezeNaRoditelje ili u iznimke s razlogom", veza)
		}
		if ima && kljuc != kljucZapisa(roditelj) {
			t.Errorf("strani ključ %s pokazuje na stupac %s, a primjena roditelja traži po %s", veza, kljuc, kljucZapisa(roditelj))
		}
	}
	nuzno(t, rows.Err())
	for _, r := range vezeNaRoditelje {
		veza := r.dijete + "." + r.stupac + "→" + r.roditelj
		if !uShemi[veza] && bezKljuca[veza] == "" {
			t.Errorf("veza %s iz vezeNaRoditelje nije strani ključ u shemi", veza)
		}
	}
	for veza := range bezKljuca {
		if uShemi[veza] {
			t.Errorf("veza %s sad je strani ključ u shemi: ukloniti je s popisa bezKljuca", veza)
		}
		dijete, ostatak, _ := strings.Cut(veza, ".")
		stupac, roditelj, _ := strings.Cut(ostatak, "→")
		if !slices.Contains(vezeNaRoditelje, vezaNaRoditelja{dijete, stupac, roditelj}) {
			t.Errorf("veza %s s popisa bezKljuca nije u vezeNaRoditelje", veza)
		}
		var ima bool
		nuzno(t, c.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM pragma_table_info(?) WHERE name = ?)`, dijete, stupac).Scan(&ima))
		if !ima {
			t.Errorf("veza %s: tablica %s nema stupac %s", veza, dijete, stupac)
		}
	}
	for veza := range iznimke {
		if !uShemi[veza] {
			t.Errorf("iznimka %s više nije strani ključ u shemi: ukloniti je", veza)
		}
	}
}
