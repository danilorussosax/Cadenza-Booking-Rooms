// Portale dei servizi: chi entra con Google ci torna quando esce, perché da lì
// raggiunge le altre applicazioni senza ripetere l'accesso.
export const PORTAL_URL = 'https://consrota.it';

const KEY = 'conservatory_login_google';

/** Ricorda che l'accesso in corso passa da Google (sopravvive alla 2FA e al ricaricamento). */
export const googleLogin = {
  active: () => localStorage.getItem(KEY) === '1',
  start: () => localStorage.setItem(KEY, '1'),
  clear: () => localStorage.removeItem(KEY),
};

export function goToPortal() {
  window.location.replace(`${PORTAL_URL}/accesso/servizi?uscita=cadenza`);
}
