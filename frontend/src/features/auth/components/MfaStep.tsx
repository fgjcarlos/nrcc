import { type FormEvent, useRef, useState } from 'react';
import { useT } from '@/i18n';
import { Button, Input } from '@/shared/components/ui';
import type { useAuth } from '../hooks/useAuth';
import { apiErrorCode, signInErrorMessage } from '../lib/signInError';
import { isMfaChallenge } from '../services/authService';
import { AuthAlert, AuthPage } from './AuthPage';

export interface PendingMfa {
  username: string;
  password: string;
  mfaToken: string;
}

interface MfaStepProps {
  pending: PendingMfa;
  login: ReturnType<typeof useAuth>['login'];
  verifyMfa: ReturnType<typeof useAuth>['verifyMfa'];
  onDone: () => void;
  onBack: () => void;
}

const TOTP = /^\d{6}$/;
const RECOVERY = /^[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}$/;

/** Second sign-in step: a code from the authenticator app, or a recovery code. */
export function MfaStep({ pending, login, verifyMfa, onDone, onBack }: MfaStepProps) {
  const { t } = useT();
  const [recovery, setRecovery] = useState(false);
  const [code, setCode] = useState('');
  const [fieldError, setFieldError] = useState<string>();
  const [error, setError] = useState<string>();
  const [submitting, setSubmitting] = useState(false);
  // The server accepts a challenge once, right code or wrong, and for five
  // minutes. Undefined means it is spent and the next attempt needs a new one.
  const mfaToken = useRef<string | undefined>(pending.mfaToken);

  const attempt = async (value: string) => {
    if (mfaToken.current) {
      const token = mfaToken.current;
      mfaToken.current = undefined;
      try {
        await verifyMfa(token, value);
        return;
      } catch (err) {
        const reason = apiErrorCode(err);
        if (reason !== 'MFA_TOKEN_INVALID' && reason !== 'MFA_TOKEN_EXPIRED') throw err;
        // The challenge ran out before the code was checked: ask for another.
      }
    }
    const result = await login(pending.username, pending.password);
    // No challenge means MFA was turned off meanwhile, and login already signed in.
    if (isMfaChallenge(result)) await verifyMfa(result.mfaToken, value);
  };

  const handleSubmit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setError(undefined);
    const value = recovery ? code.trim().toLowerCase() : code.replace(/\s/g, '');
    if (!(recovery ? RECOVERY : TOTP).test(value)) {
      setFieldError(t(recovery ? 'auth:login.mfa.errors.recoveryFormat' : 'auth:login.mfa.errors.codeFormat'));
      return;
    }
    setFieldError(undefined);
    setSubmitting(true);
    try {
      await attempt(value);
      onDone();
    } catch (err) {
      setCode('');
      setError(
        apiErrorCode(err) === 'INVALID_CODE'
          ? t(recovery ? 'auth:login.mfa.errors.invalidRecovery' : 'auth:login.mfa.errors.invalidCode')
          : signInErrorMessage(err, t),
      );
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <AuthPage>
      <div className="space-y-1">
        <h1 className="text-balance text-xl font-bold text-ds-text-primary">{t('auth:login.mfa.title')}</h1>
        <p className="text-pretty text-sm text-ds-text-secondary">
          {t(recovery ? 'auth:login.mfa.recoveryBody' : 'auth:login.mfa.body')}
        </p>
      </div>
      <form onSubmit={handleSubmit} noValidate className="space-y-4">
        {error && <AuthAlert><p>{error}</p></AuthAlert>}
        <Input
          key={recovery ? 'recovery' : 'totp'}
          id="mfa-code"
          type="text"
          label={t(recovery ? 'auth:login.mfa.recoveryLabel' : 'auth:login.mfa.codeLabel')}
          inputMode={recovery ? 'text' : 'numeric'}
          autoComplete={recovery ? 'off' : 'one-time-code'}
          autoCapitalize="none"
          spellCheck={false}
          autoFocus
          className="min-h-11 font-mono"
          value={code}
          onChange={(event) => setCode(event.target.value)}
          error={fieldError}
        />
        <Button type="submit" variant="solid" size="lg" className="w-full" disabled={submitting} aria-busy={submitting}>
          {t(submitting ? 'auth:login.mfa.submitting' : 'auth:login.mfa.submit')}
        </Button>
      </form>
      <div className="flex flex-wrap justify-between gap-2">
        <Button
          type="button"
          variant="ghost"
          disabled={submitting}
          onClick={() => {
            setRecovery(!recovery);
            setCode('');
            setError(undefined);
            setFieldError(undefined);
          }}
        >
          {t(recovery ? 'auth:login.mfa.useApp' : 'auth:login.mfa.useRecovery')}
        </Button>
        <Button type="button" variant="ghost" disabled={submitting} onClick={onBack}>
          {t('auth:login.mfa.back')}
        </Button>
      </div>
    </AuthPage>
  );
}
