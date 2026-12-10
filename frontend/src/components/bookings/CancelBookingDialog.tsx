import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { LoaderCircle } from 'lucide-react';
import { toast } from 'sonner';
import { bookingsApi } from '@/api/bookings';
import { httpErrorMessage } from '@/lib/api';
import { Button } from '@/components/ui/button';
import { Textarea } from '@/components/ui/textarea';
import { Label } from '@/components/ui/label';
import { Alert, AlertDescription } from '@/components/ui/alert';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import type { Booking } from '@/types';
import { invalidateBookings } from '@/lib/invalidation';
import { useTranslation } from 'react-i18next';

interface Props {
  booking: Booking | null;
  onClose: () => void;
}

export function CancelBookingDialog({ booking, onClose }: Props) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [reason, setReason] = useState('');
  const [error, setError] = useState<string | null>(null);
  // Una richiesta ancora in attesa di approvazione si «ritira»: stessa API.
  const pending = booking?.status === 'pending_approval';

  const cancelMutation = useMutation({
    mutationFn: () => {
      if (!booking) return Promise.reject(new Error('Nessuna prenotazione selezionata'));
      return bookingsApi.cancel(booking.id, reason.trim() || undefined);
    },
    onSuccess: () => {
      toast.success(t('toasts.bookings.cancelled'));
      void invalidateBookings(qc);
      handleClose();
    },
    onError: (err) => {
      setError(httpErrorMessage(err));
    },
  });

  const handleClose = () => {
    setReason('');
    setError(null);
    onClose();
  };

  return (
    <Dialog open={!!booking} onOpenChange={(open) => !open && handleClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {t(pending ? 'booking.cancel_dialog.title_pending' : 'booking.cancel_dialog.title')}
          </DialogTitle>
          <DialogDescription>
            {t(
              pending
                ? 'booking.cancel_dialog.description_pending'
                : 'booking.cancel_dialog.description',
            )}
          </DialogDescription>
        </DialogHeader>

        {error && (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        )}

        <div className="space-y-2">
          <Label htmlFor="reason">{t('booking.cancel_dialog.reason_label')}</Label>
          <Textarea
            id="reason"
            rows={3}
            value={reason}
            onChange={(e) => {
              setReason(e.target.value);
            }}
            placeholder={t('booking.cancel_dialog.reason_placeholder')}
          />
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={handleClose} disabled={cancelMutation.isPending}>
            {t('booking.cancel_dialog.keep')}
          </Button>
          <Button
            variant="destructive"
            onClick={() => {
              cancelMutation.mutate();
            }}
            disabled={cancelMutation.isPending}
          >
            {cancelMutation.isPending ? (
              <LoaderCircle className="h-4 w-4 animate-spin" />
            ) : (
              t(pending ? 'booking.cancel_dialog.confirm_pending' : 'booking.cancel_dialog.confirm')
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
