import { useNavigate, useLocation, Link } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { useAuth } from '../hooks/useAuth';
import { authService, isMfaChallenge } from '../services/authService';
import { MfaStep, type PendingMfa } from './MfaStep';
import { AuthAlert, AuthPage } from './AuthPage';
import { signInErrorMessage } from '../lib/signInError';
import { toast } from 'sonner';
import { useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { useState } from 'react';

import { queryKeys } from '@/shared/lib/queryKeys';
import { useT } from '@/i18n';
import { Button, Input, buttonVariants } from '@/shared/components/ui';
import { ROUTES } from '@/shared/constants/routes';
// Messages are catalog keys; the view translates them at render.
const loginSchema = z.object({
  username: z.string().min(1, 'auth:login.errors.usernameRequired'),
  password: z.string().min(1, 'auth:login.errors.passwordRequired'),
});

type LoginFormData = z.infer<typeof loginSchema>;

export function LoginView() {
  const { t } = useT();
  const navigate = useNavigate();
  const location = useLocation();
  const { login, verifyMfa } = useAuth();
  const [pendingMfa, setPendingMfa] = useState<PendingMfa | null>(null);
  const from = (location.state as { from?: Location })?.from?.pathname || ROUTES.overview;

  // Check auth status to determine if system is initialized
  const { data: status, isLoading: isStatusLoading } = useQuery({
    queryKey: queryKeys.auth.status,
    queryFn: authService.getStatus,
    retry: false,
    staleTime: 0,
  });

  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
    setError,
    resetField,
  } = useForm<LoginFormData>({
    resolver: zodResolver(loginSchema),
  });

  const finish = () => {
    toast.success(t('auth:login.success'));
    navigate(from, { replace: true });
  };

  const onSubmit = async (data: LoginFormData) => {
    try {
      const result = await login(data.username, data.password);
      if (isMfaChallenge(result)) {
        setPendingMfa({ ...data, mfaToken: result.mfaToken });
        return;
      }
      finish();
    } catch (err: unknown) {
      // Inline only: the alert below the heading carries it, a toast would announce it twice.
      setError('root', { message: signInErrorMessage(err, t) });
    }
  };

  if (isStatusLoading) {
    return (
      <AuthPage>
        <p role="status" className="text-sm text-ds-text-secondary">{t('auth:login.checkingStatus')}</p>
      </AuthPage>
    );
  }

  if (status?.initialized === false) {
    return (
      <AuthPage>
        <h1 className="text-balance text-xl font-bold text-ds-text-primary">{t('auth:login.systemNotInitialized')}</h1>
        <p className="text-sm text-ds-text-secondary">{t('auth:login.setupAction')}</p>
        <Link to="/setup" className={buttonVariants({ variant: 'solid', size: 'lg', className: 'w-full' })}>
          {t('auth:login.createAdminAction')}
        </Link>
      </AuthPage>
    );
  }

  if (pendingMfa) {
    return (
      <MfaStep
        pending={pendingMfa}
        login={login}
        verifyMfa={verifyMfa}
        onDone={finish}
        onBack={() => {
          setPendingMfa(null);
          resetField('password');
        }}
      />
    );
  }

  return (
    <AuthPage>
      <h1 className="text-balance text-xl font-bold text-ds-text-primary">{t('auth:login.title')}</h1>
      <form onSubmit={handleSubmit(onSubmit)} className="space-y-4">
        {errors.root && <AuthAlert><p>{errors.root.message}</p></AuthAlert>}

        <Input
          id="username"
          type="text"
          label={t('auth:login.usernameLabel')}
          autoComplete="username"
          autoCapitalize="none"
          className="min-h-11"
          error={errors.username?.message && t(errors.username.message)}
          {...register('username')}
        />

        <Input
          id="password"
          type="password"
          label={t('auth:login.passwordLabel')}
          autoComplete="current-password"
          className="min-h-11"
          error={errors.password?.message && t(errors.password.message)}
          {...register('password')}
        />

        <Button
          type="submit"
          variant="solid"
          size="lg"
          className="w-full"
          disabled={isSubmitting}
          aria-busy={isSubmitting}
        >
          {isSubmitting ? t('auth:login.submitting') : t('auth:login.submit')}
        </Button>
      </form>
    </AuthPage>
  );
}
