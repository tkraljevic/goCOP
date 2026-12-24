package repository

import "gocop/internal/models"

// Hoće li se vrsta voditi prazno i napunjeno mijenja se u katalogu, a promet
// može biti stariji od te izmjene ili doći s računala koje za nju još nije
// znalo. Zato se u stanju oblik retka uvijek čita prema tome kako se vrsta
// sada vodi. Inače bi dio zalihe ostao u obliku koji se više ne nudi: ne bi
// se dao izdati, a inventura bi ga brojala još jednom.
//
// Zapisani se promet zbog kataloga ne mijenja. Redak upisan ponovno s novim
// oblikom bio bi najnovija verzija toga retka, pa bi vratio i usklađenje koje
// je drugo računalo u međuvremenu obrisalo otključavanjem inventure.

// oblikPrometaSQL je oblik u kojem se broji redak prometa p, po njegovoj
// vrsti v; isto pravilo kao models.VrstaSredstva.VodiKao. Redak vrste koje
// nema u katalogu ostaje kakav je zapisan.
const oblikPrometaSQL = `CASE WHEN v.id IS NULL THEN p.oblik
	WHEN v.oblici IN ('', '[]', 'null') THEN '` + models.OblikOsnovni + `'
	WHEN p.oblik = '` + models.OblikOsnovni + `' THEN '` + models.OblikPrazno + `'
	ELSE p.oblik END`
