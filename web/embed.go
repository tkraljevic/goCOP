package web

import "embed"

// Files sadrži ugrađene predloške i statičke resurse (CSS, JS)
//
//go:embed static/* templates/*
var Files embed.FS

// MjereR je R skripta koja iz preuzetih CSV-ova prognoze računa koliko je
// prognoza točna po dosegu; poslužuje se na stranici „O prognozi”
//
//go:embed prognoze/mjere.R
var MjereR []byte
