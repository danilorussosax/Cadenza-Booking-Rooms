#import "../stile.typ": *
#import "../diagrammi.typ": *
#import "../metadati.typ": progetto, link-commit

#capitolo([02 / Architettura], [Mappa dei processi], [La mappa segue i binari presenti nel commit. Le frecce indicano i flussi effettivi illustrati. Il Gateway resta uno scheletro; il Control Plane espone già API.], in-indice: true)

#mappa-processi()

In self-hosted il Core serve anche React/PWA e non occorre il Control Plane. Il Worker gestisce posta, job e backup; il Processor produce gli export. Per il SaaS il Control Plane espone API di provisioning e gestione moduli; il ripristino è un’operazione da riga di comando.

#fonti(
  ([Core · composizione delle API], "cmd/core/main.go"),
  ([Gateway · entry point], "cmd/gateway/main.go"),
  ([Control Plane · entry point], "cmd/control-plane/main.go"),
)
