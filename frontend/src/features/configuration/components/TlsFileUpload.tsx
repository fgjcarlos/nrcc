import { useRef, useState } from 'react';
import { Loader2, Upload } from 'lucide-react';
import { notify } from '@/shared/lib/notify';
import { useT } from '@/i18n';
import { configService, type TlsFileKind } from '../services';

/** Mirrors the server cap (service.MaxTLSFileBytes) so an oversized file fails fast. */
const MAX_TLS_FILE_BYTES = 256 * 1024;

interface TlsFileUploadProps {
  kind: TlsFileKind;
  disabled?: boolean;
  /** Receives the path Node-RED must use for the stored file. */
  onUploaded: (path: string) => void;
}

/** Upload button beside a TLS path field; on success it fills that field. */
export function TlsFileUpload({ kind, disabled, onUploaded }: TlsFileUploadProps) {
  const { t } = useT();
  const inputRef = useRef<HTMLInputElement>(null);
  const [uploading, setUploading] = useState(false);

  const handleChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    if (file.size > MAX_TLS_FILE_BYTES) {
      notify.error(undefined, t('configuration:tls.tooLarge'));
      e.target.value = '';
      return;
    }
    setUploading(true);
    try {
      const response = await configService.uploadTlsFile(kind, file);
      const path = response.data.data?.path;
      if (response.data.success && path) {
        onUploaded(path);
        notify.success(t('configuration:tls.uploaded', { filename: file.name, path }));
      } else {
        notify.error(response.data.error?.message, t('configuration:tls.uploadFailed'));
      }
    } catch (error: unknown) {
      notify.error(error, t('configuration:tls.uploadFailed'));
    } finally {
      setUploading(false);
      if (inputRef.current) inputRef.current.value = '';
    }
  };

  return (
    <>
      <button
        type="button"
        onClick={() => inputRef.current?.click()}
        disabled={disabled || uploading}
        aria-label={t(`configuration:tls.uploadLabel.${kind}`)}
        className="action-btn-secondary inline-flex shrink-0 items-center gap-1.5"
      >
        {uploading ? <Loader2 className="h-4 w-4 animate-spin" aria-hidden="true" /> : <Upload className="h-4 w-4" aria-hidden="true" />}
        {t('configuration:tls.upload')}
      </button>
      <input
        ref={inputRef}
        type="file"
        accept=".pem,.crt,.cer,.key,application/x-pem-file,text/plain"
        data-testid={`tls-upload-input-${kind}`}
        onChange={handleChange}
        className="hidden"
        tabIndex={-1}
        aria-hidden="true"
      />
    </>
  );
}
