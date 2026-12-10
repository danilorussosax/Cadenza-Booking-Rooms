// Package auth gestisce l'autenticazione della 2.0 in modo compatibile con la
// 1.x (backend Node/Express): chi passa dalla 1.x alla 2.0 non deve rifare il
// login né cambiare password.
//
// Fonti di verità della 1.x: backend/middleware/auth.js (authenticate,
// requireRole, requireApproved, requireCompleteProfile, signToken),
// backend/services/twoFa.js (token temporanei pre-2FA),
// backend/lib/secrets.js (JWT_SECRET), backend/lib/config.js (JWT_EXPIRES_IN,
// BCRYPT_COST, TWO_FA_GRACE_DAYS) e backend/models/User.js (hash bcryptjs,
// tokenVersion).
//
// Contenuto:
//   - token.go: firma e verifica dei JWT HS256 con gli stessi claim della 1.x
//     (id, email, role, tokenVersion, iat, exp; tfa per i token pre-2FA);
//   - password.go: hash e verifica bcrypt compatibili con bcryptjs;
//   - config.go: segreto JWT e durata stile `ms` (JWT_EXPIRES_IN);
//   - middleware.go: middleware net/http Authenticate, RequireRole,
//     RequireApproved, RequireCompleteProfile, Require2FAForAdmin.
//
// La compatibilità è provata contro le librerie Node vere: testdata/gen/gen.js
// genera con jsonwebtoken e bcryptjs del backend le fixture in testdata/*.json
// che i test Go verificano.
//
// Il pacchetto non accede al database: l'utente si carica tramite UserStore.
// OAuth Google/Microsoft e il flusso 2FA via email arriveranno in seguito.
package auth
