package analiza

import (
	"bufio"
	"compress/gzip"
	"encoding/csv"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// pisac piše jednu CSV datoteku paketa; ime koje završava na .gz piše se
// sažeto. Sažeta datoteka nema vremena u zaglavlju, pa isti podaci daju iste
// bajtove.
type pisac struct {
	f   *os.File
	gz  *gzip.Writer
	b   *bufio.Writer
	w   *csv.Writer
	n   int
	err error
}

func noviPisac(mapa, ime string, zaglavlje ...string) (*pisac, error) {
	f, err := os.Create(filepath.Join(mapa, ime))
	if err != nil {
		return nil, err
	}
	p := &pisac{f: f}
	var w io.Writer = f
	if strings.HasSuffix(ime, ".gz") {
		p.gz = gzip.NewWriter(f)
		w = p.gz
	}
	p.b = bufio.NewWriterSize(w, 1<<20)
	p.w = csv.NewWriter(p.b)
	p.red(zaglavlje...)
	p.n = 0
	return p, nil
}

// red upiše redak; prva greška ostaje i vraća je zatvori.
func (p *pisac) red(polja ...string) {
	if p.err == nil {
		p.err = p.w.Write(polja)
		p.n++
	}
}

// zatvori isprazni međuspremnike, zatvori datoteku i vrati broj redaka bez
// zaglavlja.
func (p *pisac) zatvori() (int, error) {
	p.w.Flush()
	return p.n, errors.Join(p.err, p.w.Error(), p.b.Flush(), p.zatvoriSazimanje(), p.f.Close())
}

func (p *pisac) zatvoriSazimanje() error {
	if p.gz == nil {
		return nil
	}
	return p.gz.Close()
}
