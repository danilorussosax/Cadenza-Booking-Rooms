// Package importer elabora i file degli import e degli export della 2.0
// senza HTTP: le rotte di internal/api/importapi lo usano come handler
// sottili, il processor (cmd/processor) per l'export periodico. È il porting
// dei servizi della 1.x:
//
//   - montemplate.go: il modello Excel del Monte Ore
//     (services/monteOreTemplateService.js), con gli stessi fogli, colonne,
//     intestazioni, colori, celle unite e note;
//   - monparse.go: la lettura del file compilato dal docente
//     (services/monteOreImportService.js) e le verifiche della rotta
//     (routes/monteOre/imports.js) prima di monteore.ImportPlanAsSubmitted;
//   - courses.go: l'import CSV dei corsi (POST /api/courses/import di
//     routes/courses.js);
//   - mapping.go, diff.go, integrations.go, tempstore.go: l'import anagrafico
//     di Isidata ed ESSE3 con anteprima e applicazione
//     (services/integrations/*); il parser dei file CSV/XLSX è quello di
//     internal/api/usersapi (ParseImportFile), lo stesso della 1.x;
//   - excelexport.go: l'export Excel di continuità operativa
//     (services/excelExporter.js), per istituto.
//
// Il file Excel si legge e si scrive con github.com/xuri/excelize/v2. Le
// celle si confrontano con quelle che produce o legge ExcelJS nella 1.x
// (TestIntegrazioneConfronto1xImport in internal/api/importapi).
package importer
