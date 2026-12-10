# Font dei manuali in PDF

Tutti con licenza SIL Open Font License 1.1, che ne consente la ridistribuzione insieme al documento e al repository.

| File                                                 | Famiglia                  | Licenza                                   |
| ---------------------------------------------------- | ------------------------- | ----------------------------------------- |
| `NotoSans-{Regular,Italic,Medium,SemiBold,Bold}.ttf` | Noto Sans                 | `OFL-NotoSans.txt`                        |
| `NotoSansSymbols2-Regular.ttf`                       | Noto Sans Symbols 2       | `OFL-NotoSans.txt` (Noto Project Authors) |
| `NotoSansMath-Regular.ttf`                           | Noto Sans Math            | `OFL-NotoSans.txt` (Noto Project Authors) |
| `NotoEmoji.ttf`                                      | Noto Emoji, monocromatico | `OFL-NotoEmoji.txt`                       |

Sono gli stessi font del manuale di StaffScore, più Noto Emoji per gli emoji del testo. `scripts/build-manuali.mjs` compila con `--ignore-system-fonts`, quindi il PDF è identico su ogni macchina.
