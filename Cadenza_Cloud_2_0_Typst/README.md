# Cadenza Cloud 2.0

Progetto Typst dello studio «Architettura, stack e scalabilità».

## Aprire e compilare

Estrai tutta la cartella e apri `main.typ` come documento principale. Da terminale, esegui il comando dalla cartella estratta.

```sh
typst compile --font-path fonts main.typ Cadenza_Cloud_2_0_Architettura.pdf
```

Per aggiornare il PDF a ogni salvataggio, usa `typst watch --font-path fonts main.typ Cadenza_Cloud_2_0_Architettura.pdf`. Per l’editor web di Typst, carica i file mantenendo le sottocartelle e seleziona `main.typ` come file principale.

La compilazione è stata verificata con Typst 0.15.1. Il progetto usa le funzioni native di Typst. Inter è incluso in `fonts/` con licenza SIL Open Font License. Non è necessario installarlo sul Mac. Per usare i caratteri di riserva inclusi nella CLI:

```sh
typst compile --ignore-system-fonts --input 'font-testo=New Computer Modern' --input 'font-titoli=Libertinus Serif' main.typ Cadenza_Cloud_2_0_Architettura.pdf
```

## Aggiornare lo studio

| Percorso | Cosa contiene |
| --- | --- |
| `main.typ` | Ordine dei capitoli e definizione della pagina |
| `metadati.typ` | Titolo, branch, commit, data e indirizzo del repository |
| `capitoli/` | Testo, tabelle, riquadri e riferimenti per capitolo |
| `diagrammi.typ` | Nodi, frecce, etichette dei diagrammi e schede dei valori |
| `stile.typ` | Palette, tipografia, icone, indice automatico e componenti |
| `copertina.typ` e `assets/copertina.jpg` | Composizione della copertina e illustrazione |

Quando aggiorni l’analisi a un nuovo commit, modifica `metadati.typ` e verifica i contenuti tecnici e gli eventuali riferimenti alle righe. I link alle fonti usano il commit indicato nei metadati. I numeri di pagina dell’indice si ricalcolano in compilazione. Il testo scorre su più pagine se un capitolo si allunga. I diagrammi usano posizioni esplicite per mantenere l’allineamento di nodi e frecce.
