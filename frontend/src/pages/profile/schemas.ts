import { z } from 'zod';
import { newPasswordField } from '@/lib/passwordPolicy';

// I messaggi sono chiavi di `auth.validation.*`, tradotte nel form con
// `translateValidation` (lib/passwordPolicy).

// =====================================================
// Personal info form
// =====================================================
export const personalSchema = z.object({
  firstName: z.string().min(1, 'first_name_required'),
  lastName: z.string().min(1, 'last_name_required'),
  matricola: z.string().optional(),
  courseId: z.string().optional(),
});
export type PersonalValues = z.infer<typeof personalSchema>;

// =====================================================
// Password form
// =====================================================
export const passwordSchema = z
  .object({
    currentPassword: z.string().optional(),
    newPassword: newPasswordField(),
    confirmPassword: z.string().min(1, 'confirm_password_required'),
  })
  .refine((d) => d.newPassword === d.confirmPassword, {
    path: ['confirmPassword'],
    message: 'password_mismatch',
  });
export type PasswordValues = z.infer<typeof passwordSchema>;
