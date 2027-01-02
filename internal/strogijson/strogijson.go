// Package strogijson čita JSON datoteke naučenih parametara bez popuštanja:
// nepoznato polje, prazna vrijednost (null) i višak na kraju su greške. Te
// datoteke piše drugi program, pa greška u izvozu treba stati na čitanju, a ne u
// prognozi.
package strogijson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// Procitaj čita jedan JSON zapis u ono na što odrediste pokazuje.
func Procitaj(r io.Reader, odrediste any) error {
	sadrzaj, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("datoteka se ne može pročitati: %w", err)
	}
	if err := bezPraznina(sadrzaj); err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(sadrzaj))
	d.DisallowUnknownFields()
	if err := d.Decode(odrediste); err != nil {
		return fmt.Errorf("neispravan JSON: %w", err)
	}
	if d.More() {
		return errors.New("poslije kraja zapisa stoji još nešto")
	}
	return nil
}

// bezPraznina javlja mjesto prve vrijednosti null. JSON bi je tiho pročitao
// kao nulu, a u izvozu znači broj koji nije izračunat.
func bezPraznina(sadrzaj []byte) error {
	d := json.NewDecoder(bytes.NewReader(sadrzaj))
	d.UseNumber()
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("neispravan JSON: %w", err)
		}
		if t == nil {
			red := 1 + bytes.Count(sadrzaj[:d.InputOffset()], []byte("\n"))
			return fmt.Errorf("u %d. retku stoji prazna vrijednost (null)", red)
		}
	}
}
