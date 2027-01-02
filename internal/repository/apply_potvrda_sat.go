package repository

// Sat računala s ključem mreže i potpisane odluke. Odluke jednog zapisa stoje
// redom vremena, pa odluka potpisana dok sat kasni, ili poslije one koja je
// potpisana dok je išao naprijed, ne bi stala na svoje mjesto: zapis bi na
// svim računalima zadržao prava koja je imao prije nje.

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gocop/internal/ledger"
	"gocop/internal/razmjena"
)

// ErrSatOdluke: u povijesti zapisa stoji verzija ili odluka toliko ispred sata
// da nova ne bi stala iza nje. Ne zna se je li kriv sat ili ona, pa se ništa
// ne potpisuje.
var ErrSatOdluke = errors.New("promjena prava nije spremljena: u povijesti ovog računa ili dužnosti stoji zapis s vremenom koje na ovom računalu " +
	"još nije došlo. Provjeri datum i vrijeme na računalu i po potrebi ih namjesti. Ako su točni, taj je zapis neispravan: " +
	"ponovno pokreni program, pa na stranici Održavanje baze odaberi „Obriši neispravne zapise”")

// satOdluke je vrijeme koje se upisuje u odluku (var samo zbog testa)
var satOdluke = time.Now

// satIsteka je vrijeme po kojem se gleda je li uprava istekla (var samo zbog testa)
var satIsteka = time.Now

// provjeriSatOdluke vraća ErrSatOdluke kad o zapisu u knjizi stoji nešto dalje
// od ledger.NajviseIzaPrethodne ispred sata
func provjeriSatOdluke(ctx context.Context, tx *sql.Tx, entitet, id string, sada time.Time) error {
	zadnje, err := zadnjeMjesto(ctx, tx, entitet, id)
	if t, _ := ledger.VrijemeOznake(zadnje); err == nil && t.After(sada.Add(ledger.NajviseIzaPrethodne)) {
		err = ErrSatOdluke
	}
	return err
}

// provjeriMjestoIzmjene vraća ErrSatOdluke kad upravo upisana vlastita verzija
// v nije zadnja u povijesti zapisa, a mijenja prava: ono što stoji iza nje
// nadjačalo bi izmjenu na svim računalima. Izmjena koja prava ne dira (npr.
// prijava) prolazi.
func provjeriMjestoIzmjene(ctx context.Context, tx *sql.Tx, v ledger.Version, drugdje stanjePrava) error {
	prava, _ := ogradePrava[v.Entity].prava(v) // verzija koju je program upravo napisao da se pročitati
	if istaPrava(v.Entity, prava, drugdje.prava) {
		return nil
	}
	zadnje, err := zadnjeMjesto(ctx, tx, v.Entity, v.EntityID)
	if err == nil && zadnje > v.VersionID {
		err = ErrSatOdluke
	}
	return err
}

// zadnjeMjesto je najveće mjesto u redoslijedu među verzijama zapisa i
// odlukama o njemu iz knjige
func zadnjeMjesto(ctx context.Context, tx *sql.Tx, entitet, id string) (string, error) {
	verzije, err := verzijeZapisaTx(ctx, tx, entitet, id)
	if err != nil {
		return "", err
	}
	odluke, _, err := odlukeZaStanje(ctx, tx, entitet, id)
	return odluke.zadnjeMjesto(verzije), err
}

// zadnjeMjesto je najveće mjesto u redoslijedu među verzijama zapisa i
// odlukama o njemu
func (o odlukeZapisa) zadnjeMjesto(verzije []ledger.Version) string {
	z, zadnje := izracun{odluke: o}, ""
	for _, v := range verzije {
		zadnje = max(zadnje, z.mjesto(v))
	}
	for _, sve := range []map[string]razmjena.PotvrdaPrava{o.potvrde, o.odbijanja} {
		for _, p := range sve {
			zadnje = max(zadnje, mjestoOdluke(p))
		}
	}
	return zadnje
}
