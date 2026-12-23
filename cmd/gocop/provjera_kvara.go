package main

import (
	"gocop/internal/service"
)

// spojiProvjeruKvara daje aktu, izvješću u 07:00 i listu dnevnika COP-a istu
// provjeru kvara mjernog uređaja: prepoznate kvarove, oznake operatera i
// čekanje ručnog očitanja. Ti dokumenti tada ne upisuju sami vrijednost
// uređaja u kvaru (Odluke (23. 12. 2026.)).
func spojiProvjeruKvara(kvarovi service.MjerilaKvara, oznake service.OznakeKvara, cekanja service.CekanjaRucnog,
	akt *service.AktService, izvjesca *service.IzvjescaService, dnevnik *service.JournalService) {
	p := service.NovaProvjeraKvara(kvarovi, oznake, cekanja)
	akt.SetProvjeraKvara(p)
	izvjesca.SetProvjeraKvara(p)
	dnevnik.SetProvjeraKvara(p)
}
