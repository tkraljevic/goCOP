package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"gocop/internal/models"
	"gocop/internal/peers"
	"gocop/internal/vektorskakarta"
	"gocop/internal/web"
)

// ponovniPokusajKarte je razmak između ponovnih pokušaja čitanja opisa karte
// bez interneta kad čitanje pri pokretanju ne uspije (var zbog testova)
var ponovniPokusajKarte = 10 * time.Second

// ucitajKartuBezInterneta pri pokretanju čita opis zadane karte bez interneta.
// Kad čitanje iz baze ne uspije, zapiše grešku u dnevnik, označi opis
// nepoznatim (da prijenos karte ne pospremi dotad stigle dijelove) i u
// pozadini pokušava ponovno dok čitanje ne uspije, dok opis ne postavi
// razmjena ili dok se program ne zaustavi.
func ucitajKartuBezInterneta(ctx context.Context, citaj func(context.Context) (*models.VektorskaKarta, error)) <-chan struct{} {
	gotovo := make(chan struct{})
	k, err := citaj(ctx)
	if err == nil {
		models.SetVektorskaKarta(k)
		close(gotovo)
		return gotovo
	}
	models.SetVektorskaKartaNepoznata()
	log.Printf("karta bez interneta: opis nije pročitan pri pokretanju: %v (pokušavam ponovno; mapa karata se dotad ne posprema)", err)
	go func() {
		defer close(gotovo)
		t := time.NewTicker(ponovniPokusajKarte)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if !models.VektorskaKartaNepoznata() {
				return
			}
			k, err := citaj(ctx)
			if err != nil {
				log.Printf("karta bez interneta: ponovno čitanje opisa nije uspjelo: %v", err)
				continue
			}
			models.SetVektorskaKarta(k)
			log.Printf("karta bez interneta: opis je pročitan naknadno")
			return
		}
	}()
	return gotovo
}

// prijaviKartu: karta bez interneta stiže razmjenom u dijelovima, a dok
// traje obrana samo u lokalnoj mreži. Prijenos karte nad mapom karata uz
// bazu prijavi se razmjeni i preda poslužitelju, koji iz njega daje stanje
// na Administraciji › Karte i ključ karta u stanju razmjene. Zove se prije
// Serve, Announce, RunAutoSync i weba. Greška je redak koji main zapiše
// prije izlaza.
func prijaviKartu(server *web.Server, s *peers.Service, dbPath string, uObrani func(context.Context) bool) error {
	p := vektorskakarta.Novi(vektorskakarta.MapaKarata(dbPath), models.VektorskaKartaPrograma, uObrani)
	if err := p.Prijavi(s); err != nil {
		return fmt.Errorf("karta bez interneta: dijelovi karte ne idu razmjenom: %w", err)
	}
	server.SetPrijenosKarte(p)
	return nil
}
