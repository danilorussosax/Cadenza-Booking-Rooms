// Package tenancy risolve il tenant dall'host (sottodominio → UUID → stato → pool) e costruisce il contesto immutabile per richiesta: tenant ID, pool, fuso orario, identità. Un host sconosciuto viene rifiutato, senza istituto di default.
package tenancy
