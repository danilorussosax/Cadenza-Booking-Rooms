// Documento principale di un manuale di Cadenza. Non si compila a mano:
// lo usa scripts/build-manuali.mjs, che prepara il corpo dal Markdown e passa
// i dati con --input:
//   corpo        percorso (dalla radice del repository) del corpo Typst generato
//   titolo       es. "Manuale amministratore"
//   sottotitolo  facoltativo
//   versione     es. "Cadenza 1.23.2 · 10 dicembre 2026"
//   destinatari, prerequisiti  facoltativi, dal riquadro iniziale del Markdown
#import "/docs/manuale/stile.typ": *

#let titolo = sys.inputs.at("titolo", default: "Manuale")
#let sottotitolo = sys.inputs.at("sottotitolo", default: none)
#let versione = sys.inputs.at("versione", default: "Cadenza")

#copertina(titolo: titolo, sottotitolo: sottotitolo, piede: versione,
  destinatari: sys.inputs.at("destinatari", default: none),
  prerequisiti: sys.inputs.at("prerequisiti", default: none))
#show: manuale.with(titolo: titolo, versione: versione + " · " + titolo)
#indice()
#include sys.inputs.at("corpo")
