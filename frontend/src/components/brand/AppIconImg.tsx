import { useState, type ImgHTMLAttributes } from 'react';
import { DEFAULT_APP_ICON } from '@/hooks/useAppIcon';

/**
 * Icona dell'istituto con ripiego sul marchio predefinito: se l'immagine
 * configurata non si carica (file rimosso, percorso di una versione
 * precedente), si mostra /logo3.png invece di un'immagine rotta. Un solo
 * tentativo di ripiego, così un errore anche sul predefinito non va in loop.
 */
export function AppIconImg({ src, onError, ...props }: ImgHTMLAttributes<HTMLImageElement>) {
  const [failedSrc, setFailedSrc] = useState<string | undefined>();
  const current = failedSrc === src ? DEFAULT_APP_ICON : src;
  return (
    <img
      {...props}
      src={current}
      onError={(e) => {
        if (current !== DEFAULT_APP_ICON) setFailedSrc(src);
        onError?.(e);
      }}
    />
  );
}
