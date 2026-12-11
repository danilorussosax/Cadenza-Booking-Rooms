-- +goose Up
-- I percorsi del vecchio marchio in frontend/public/logo-app/ sono stati
-- tolti dal repository (marchio unico /logo3.png, commit 5d2d780 della 1.x),
-- ma alcuni server della 1.x li conservavano: un istituto importato con uno
-- di questi appIconUrl mostrava un'immagine rotta. Solo dati, nessuno schema.
UPDATE institutes
SET "appIconUrl" = '/logo3.png'
WHERE "appIconUrl" IN ('/logo-app/logo3.png', '/logo-app/cadenza.png', '/logo-app/cadenza-classic.png');

-- +goose Down
-- Nessun ritorno: i file del vecchio marchio non esistono più.
SELECT 1;
