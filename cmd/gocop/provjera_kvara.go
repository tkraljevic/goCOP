package main

import (
	"gocop/internal/repository"
	"gocop/internal/service"
	"gocop/internal/web"
)

// primateljiKvara su dijelovi programa koji čitaju kvar mjernog uređaja:
// dokumenti (akt, izvješće u 07:00, list dnevnika COP-a) i zasloni
// (naslovna, popis letava, stranica letve, izvješće letve i zid).
type primateljiKvara struct {
	akt      *service.AktService
	izvjesca *service.IzvjescaService
	dnevnik  *service.JournalService
	server   *web.Server
	zid      *service.ZidService
}

// spojiProvjeruKvara daje svim primateljima istu provjeru kvara mjernog
// uređaja: prepoznate kvarove, oznake operatera i čekanje ručnog
// očitanja. Dokumenti tada ne upisuju sami vrijednost uređaja u kvaru, a
// zasloni stadij uzimaju po istom pravilu (Odluke (23. 12. 2026.)).
func spojiProvjeruKvara(kvarovi service.MjerilaKvara, oznake *repository.KvarUredjajaRepository, ocitanja *repository.ReadingRepository,
	za primateljiKvara) *service.ProvjeraKvara {
	p := service.NovaProvjeraKvara(kvarovi, oznake.ZaLetvu, ocitanja).UzPopise(oznake.PoLetvama, ocitanja)
	za.akt.SetProvjeraKvara(p)
	za.izvjesca.SetProvjeraKvara(p)
	za.dnevnik.SetProvjeraKvara(p)
	za.server.SetProvjeraKvara(p)
	za.zid.SetProvjeraKvara(p)
	return p
}
