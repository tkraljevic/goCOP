package repository

import (
	"context"
	"database/sql"
	"slices"
	"strings"
)

// Oznaka izdanja (readings.izdanje) kaže da je očitanje uloženo u arhivu
// ovog računala. Upisuje je ulaganje, bez verzije, i ne putuje razmjenom.
// Izmjena koja promijeni nešto od onoga što je ulaganje stavilo u arhivu
// oznaku briše, pa ulaganje očitanje uzme ponovno, a pospremanje ga dotad
// ne briše. Izmjena koja to ne dira oznaku ostavlja.

// stupciArhive su stupci očitanja koji idu u arhivu: sve što čita
// ulaganje.ocitanjaZaUlaganje osim oznake i izdanja, uz letvu po kojoj ih
// čita, te sirova vrijednost i podrijetlo, koje svježa arhiva čita za
// očitanja bez oznake. Kota kaže da vodostaj još ne ulazi.
var stupciArhive = []string{"station_id", "measured_at", "level_cm", "temp_c", "flow_m3s", "temp_note",
	"flow_method", "flow_note", "quality", "source", "observer", "note", "vrsta_biljeske", "sirovo_cm", "origin", "kota_cm"}

// otisakArhive spoji stupce arhive retka u jednu vrijednost za usporedbu.
var otisakArhive = "json_array(" + strings.Join(stupciArhive, ", ") + ")"

// OtisakArhive je SQL izraz koji spoji stupce arhive retka očitanja u jednu
// vrijednost, da ulaganje označi samo očitanje koje se od čitanja nije
// promijenilo.
func OtisakArhive() string { return otisakArhive }

// StupciArhive vraća stupce očitanja koji idu u arhivu, da ulaganje može
// provjeriti da ne čita nijedan drugi.
func StupciArhive() []string {
	return slices.Clone(stupciArhive)
}

// pazeciNaArhivu izvede izmjenu očitanja id i obriše mu oznaku izdanja kad
// se promijeni ono što ide u arhivu. Očitanje koje je izmjena tek upisala
// nema oznaku, pa ga ne dira.
func pazeciNaArhivu(ctx context.Context, tx *sql.Tx, id string, izmijeni func() error) error {
	var prije sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT `+otisakArhive+` FROM readings WHERE id = ?`, id).Scan(&prije)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err := izmijeni(); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE readings SET izdanje = '' WHERE id = ? AND izdanje <> '' AND `+otisakArhive+` IS NOT ?`,
		id, prije)
	return err
}
