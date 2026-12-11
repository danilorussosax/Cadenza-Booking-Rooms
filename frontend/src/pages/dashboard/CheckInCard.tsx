import { motion } from 'framer-motion';
import { CheckCircle2, MapPin, QrCode } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Card, CardContent } from '@/components/ui/card';
import type { Booking } from '@/types';

// La presenza si conferma solo inquadrando il QR affisso all'aula: la card
// ricorda l'obbligo e indica le aule, ma non apre il check-in (senza il token
// del QR il server lo rifiuta con CHECKIN_QR_REQUIRED).
export function CheckInCard({ bookings }: { bookings: Booking[] }) {
  const { t } = useTranslation();
  const roomNames = bookings
    .slice(0, 2)
    .map((b) => ({ id: b.id, name: b.room?.name }))
    .filter((r): r is { id: number; name: string } => Boolean(r.name));
  return (
    <motion.div initial={{ opacity: 0, y: 8 }} animate={{ opacity: 1, y: 0 }}>
      <Card className="border-amber-300/60 bg-amber-50/60 dark:border-amber-500/30 dark:bg-amber-500/10">
        <CardContent className="flex flex-col gap-3 p-5 sm:p-6 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex items-start gap-3">
            <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full bg-amber-100 ring-1 ring-amber-300 dark:bg-amber-500/20 dark:ring-amber-400/40">
              <CheckCircle2 className="h-5 w-5 text-amber-700 dark:text-amber-300" />
            </span>
            <div className="space-y-0.5">
              <p className="font-medium">{t('check_in.dashboard_card_title')}</p>
              <p className="text-sm text-muted-foreground">
                {t(
                  bookings.length === 1
                    ? 'check_in.dashboard_card_help_one'
                    : 'check_in.dashboard_card_help_other',
                  { count: bookings.length },
                )}
              </p>
              <p className="inline-flex items-start gap-1.5 text-sm text-amber-800 dark:text-amber-200">
                <QrCode className="mt-0.5 h-4 w-4 shrink-0" />
                {t('check_in.dashboard_card_scan_hint')}
              </p>
            </div>
          </div>
          {roomNames.length > 0 && (
            <ul className="flex flex-wrap gap-2">
              {roomNames.map((r) => (
                <li
                  key={r.id}
                  className="inline-flex items-center gap-1 rounded-full bg-amber-100 px-3 py-1 text-sm font-medium text-amber-900 ring-1 ring-amber-300 dark:bg-amber-500/20 dark:text-amber-100 dark:ring-amber-400/40"
                >
                  <MapPin className="h-3.5 w-3.5" />
                  {r.name}
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>
    </motion.div>
  );
}
