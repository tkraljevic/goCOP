package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"gocop/internal/config"
	"gocop/internal/peers"
	"gocop/internal/web"
)

// provjeriPokretanje su provjere prije otvaranja baze, dakle i prije
// migracije: ključ čvora (provjeriKljuc), pa ime protokola mreže pod kojim
// je baza ušla u mrežu (peers.ProvjeriProtokolMreze). Kopirana mapa
// podataka pokrenuta s drugim [sync] protokol ne kreće, da testna simulacija
// ne radi s pravim članstvom. Obje provjere iz baze samo čitaju, ali SQLite
// pri zatvaranju u nju upiše WAL koji je ostao od prekinutog rada i obriše ga.
// Tekst za korisnika daje porukaPokretanja, ovdje i nigdje drugdje.
func provjeriPokretanje(cfg config.Config, cfgFrom string, dopustiNovi bool) error {
	if err := provjeriKljuc(cfg, cfgFrom, dopustiNovi); err != nil {
		return porukaPokretanja(err)
	}
	if err := peers.ProvjeriProtokolMreze(cfg.DB, cfg.Sync.Protokol); err != nil {
		return porukaPokretanja(err)
	}
	// prvo pokretanje novog izdanja kopira bazu prije nego je promijeni, i
	// bez Postave (slika za Docker, ručno pokretanje). Kopija bazu ne dira.
	// Glavna je baza ovdje u pravilu već bez WAL-a, jer su ga provjere iznad
	// upisale u nju; uz bazu sadržaja WAL može još stajati.
	return kopijaUzPokretanje(cfg.DB)
}

// porukaPokretanja daje tekst za korisnika kad provjera pokretanja ne pusti
// čvor. peers vraća grešku s podacima i kratkim tekstom, a rečenicu (uputu
// za ključ čvora s Exchangeom, Dockerom, NAS-om, docs/INSTALACIJA.md i
// zadanim imenom čvora; gocop.toml i goCOP uz ime protokola) piše goCOP, na
// ovom jednom mjestu, za pokretanje s gocop.toml i bez njega. Prevedena
// greška omata izvornu, pa errors.As i dalje nalazi *peers.KljucNedostaje,
// *peers.ProtokolDrugeMreze i *peers.NeispravnoImeProtokola. Ostale greške
// prolaze kakve jesu.
func porukaPokretanja(err error) error {
	var (
		nema  *peers.KljucNedostaje
		drugi *peers.ProtokolDrugeMreze
		krivo *peers.NeispravnoImeProtokola
		tekst string
	)
	switch {
	case errors.As(err, &nema):
		tekst = uputaKljuca(nema)
	case errors.As(err, &drugi):
		tekst = porukaDrugeMreze(drugi)
	case errors.As(err, &krivo):
		tekst = porukaImenaProtokola
	default:
		return err
	}
	return &odbijenoPokretanje{tekst: tekst, uzrok: err}
}

// odbijenoPokretanje je greška provjere pokretanja s tekstom za korisnika
type odbijenoPokretanje struct {
	tekst string
	uzrok error
}

func (e *odbijenoPokretanje) Error() string { return e.tekst }
func (e *odbijenoPokretanje) Unwrap() error { return e.uzrok }

// provjeriKljuc je provjera ključa čvora pri pokretanju
// (peers.ProvjeriKljucCvora) uz ono što zna samo pokretanje: nedostaje li
// uz bazu i gocop.toml, a s njim i ime čvora (kućni server, 5. 10. 2026.: mover
// je odnio oboje). Tada odbijanje kaže i za postavke, a novi identitet uz
// zastavicu javlja pod kojim imenom čvor kreće.
func provjeriKljuc(cfg config.Config, cfgFrom string, dopustiNovi bool) error {
	noviIdentitet, err := peers.ProvjeriKljucCvora(cfg.DB, dopustiNovi)
	if cfgFrom != "" {
		return err
	}
	postavke := filepath.Join(filepath.Dir(cfg.DB), config.FileName)
	var nema *peers.KljucNedostaje
	if errors.As(err, &nema) {
		nema.Postavke = postavke
	}
	if noviIdentitet {
		log.Printf("Ime čvora: uz bazu nema ni postavki %s, pa čvor s novim ključem kreće pod imenom %s. Ako je u mreži bio pod drugim imenom, odmah ga zaustavi, vrati postavke ili ih napiši s tim imenom (redak id = \"…\" pod [node]) i ponovno ga pokreni, prije ponovnog primanja u mrežu.",
			postavke, cfg.Node.ID)
	}
	return err
}

// odbijPokretanje završava pokretanje koje provjera nije pustila (npr.
// postojeća baza bez ključa čvora): razlog ide u dnevnik, a izlazni kod je
// 1. Pod Postavom (-upravitelj) čvor najprije ostane upaljen dok ga ona ne
// zaustavi (cekajOdbijen); vidi web.OdbijenoPokretanje.
func odbijPokretanje(ctx context.Context, podPostavom bool, addr string, razlog error, ulaz io.Reader) int {
	log.Print(razlog)
	if podPostavom {
		cekajOdbijen(ctx, addr, razlog.Error(), ulaz)
	}
	return 1
}

// cekajOdbijen drži odbijeni čvor upaljenim dok Postava ne zatvori ulaz ili
// dok ctx traje: na portu web sučelja, samo na ovom računalu, /zdravlje
// odgovara izdanjem, a ploča kaže zašto čvor ne radi. Baza se ne otvara i
// ništa se ne zapisuje. Kad ni port nije slobodan, odmah se vraća.
func cekajOdbijen(ctx context.Context, addr, razlog string, ulaz io.Reader) {
	portovi, err := portoviOdbijenog(addr)
	var ln net.Listener
	if err == nil {
		ln, err = slusajNaOvomRacunalu(portovi)
	}
	if err != nil {
		log.Printf("Postava će čvor vidjeti kao pao: port web sučelja %q nije dostupan (%v)", addr, err)
		return
	}
	srv := &http.Server{Handler: web.OdbijenoPokretanje(razlog), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	log.Printf("Čvor ne radi, ali pod Postavom ostaje upaljen dok ga ona ne zaustavi, da ga pri nadogradnji ne zamijeni prethodnim izdanjem, koje ovu provjeru možda nema. Razlog piše i na http://localhost:%d/ na ovom računalu.",
		ln.Addr().(*net.TCPAddr).Port)
	stop := make(chan os.Signal, 1)
	go cekajZatvaranjeUlaza(ulaz, stop)
	select {
	case <-ctx.Done():
	case <-stop:
	}
	_ = srv.Close() // čvor ionako izlazi; greška zatvaranja ništa ne mijenja
	// Close ne zatvara slušatelja kojeg Serve još nije preuzeo (gašenje odmah
	// nakon pokretanja), pa bi port ostao otvoren
	_ = ln.Close()
}

// portoviOdbijenog su portovi na kojima Postava pita /zdravlje: port iz
// adrese web sučelja, a uz zadani 80 i rezervni 8080, na koji i čvor sam
// prelazi kad je 80 zauzet
func portoviOdbijenog(addr string) ([]string, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if port == "80" {
		return []string{"80", "8080"}, nil
	}
	return []string{port}, nil
}

// slusajNaOvomRacunalu otvara prvi slobodan od portova na 127.0.0.1, gdje
// ga pita Postava; iz mreže odbijeni čvor nije dostupan
func slusajNaOvomRacunalu(portovi []string) (ln net.Listener, err error) {
	for _, port := range portovi {
		if ln, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", port)); err == nil {
			return ln, nil
		}
	}
	return nil, err
}
