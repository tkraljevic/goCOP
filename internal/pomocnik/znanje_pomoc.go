package pomocnik

import (
	"context"
	"database/sql"
	"strings"
)

// ErrNemaSidra: u Pomoći nema poglavlja ni podnaslova s tim sidrom
var ErrNemaSidra error = &GreskaUpita{Poruka: "Tog sidra nema u Pomoći. Pozovi search_knowledge s riječima pitanja i uzmi poveznicu iz rezultata; sidro ne sastavljaj sam."}

// stupciPoglavlja su stupci odlomaka Pomoći dodani za read_help. Baza
// sjemenki iz ranijeg izdanja ih nema, a odlomci se upisuju iznova pri
// svakom pokretanju, pa se stupci samo dodaju.
var stupciPoglavlja = []string{"poglavlje", "naslov_poglavlja", "podnaslov"}

// dopuniOdlomke dodaje stupce poglavlja odlomcima Pomoći iz ranijeg izdanja
func dopuniOdlomke(d *sql.DB) error {
	for _, stupac := range stupciPoglavlja {
		var ima int
		if err := d.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('odlomci_pomoci') WHERE name = ?`, stupac).Scan(&ima); err != nil {
			return err
		}
		if ima > 0 {
			continue
		}
		if _, err := d.Exec(`ALTER TABLE odlomci_pomoci ADD COLUMN ` + stupac + ` TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	return nil
}

// DioPomoci je jedan odlomak poglavlja Pomoći: sidro, naslov i čisti tekst
type DioPomoci struct {
	Sidro, Naslov, Tekst string
}

// PoglavljePomoci je poglavlje Pomoći ili podnaslov s vlastitim sidrom:
// traženo sidro, sidro poglavlja, naslov i odlomci redom kao u Pomoći
type PoglavljePomoci struct {
	Sidro, Poglavlje, Naslov string
	Dijelovi                 []DioPomoci
}

// Poglavlje čita Pomoć po sidru (i iz poveznice /pomoc#sidro): sidro
// poglavlja daje cijelo poglavlje, sidro podnaslova h3 njegov odlomak i
// odlomke njegovih h4, a sidro h4 samo taj odlomak
func (z *Znanje) Poglavlje(ctx context.Context, sidro string) (PoglavljePomoci, error) {
	sidro = ocistiSidro(sidro)
	if sidro == "" {
		return PoglavljePomoci{}, upita("Nedostaje obavezni parametar anchor (poveznica iz search_knowledge). Pozovi ponovno s njim.")
	}
	rows, err := z.db.QueryContext(ctx, `SELECT sidro, naslov, tekst, poglavlje, naslov_poglavlja FROM odlomci_pomoci
		WHERE poglavlje = ?1 OR sidro = ?1 OR podnaslov = ?1 ORDER BY id`, sidro)
	if err != nil {
		return PoglavljePomoci{}, err
	}
	defer rows.Close()
	var cijelo, podnaslov PoglavljePomoci
	for rows.Next() {
		var d DioPomoci
		var poglavlje, naslovPoglavlja string
		if err := rows.Scan(&d.Sidro, &d.Naslov, &d.Tekst, &poglavlje, &naslovPoglavlja); err != nil {
			return PoglavljePomoci{}, err
		}
		if poglavlje == sidro {
			dodajDio(&cijelo, d, poglavlje, zadaniTekst(naslovPoglavlja, d.Naslov))
		} else {
			dodajDio(&podnaslov, d, poglavlje, d.Naslov)
		}
	}
	if err := rows.Err(); err != nil {
		return PoglavljePomoci{}, err
	}
	return odabranoPoglavlje(sidro, cijelo, podnaslov)
}

// dodajDio dodaje odlomak; naslov i poglavlje uzima prvi
func dodajDio(p *PoglavljePomoci, d DioPomoci, poglavlje, naslov string) {
	if len(p.Dijelovi) == 0 {
		p.Poglavlje, p.Naslov = poglavlje, naslov
	}
	p.Dijelovi = append(p.Dijelovi, d)
}

// odabranoPoglavlje: sidro poglavlja ima prednost pred istim sidrom
// podnaslova
func odabranoPoglavlje(sidro string, cijelo, podnaslov PoglavljePomoci) (PoglavljePomoci, error) {
	p := cijelo
	if len(p.Dijelovi) == 0 {
		p = podnaslov
	}
	if len(p.Dijelovi) == 0 {
		return PoglavljePomoci{}, ErrNemaSidra
	}
	p.Sidro = sidro
	return p, nil
}

// ocistiSidro prihvaća sidro, #sidro i /pomoc#sidro
func ocistiSidro(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "#"); i >= 0 {
		s = s[i+1:]
	}
	return strings.TrimSpace(s)
}
