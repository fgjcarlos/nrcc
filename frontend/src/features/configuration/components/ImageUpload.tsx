import { useState, useRef, useEffect } from 'react';
import { Upload, X, Image as ImageIcon, Loader2 } from 'lucide-react';
import { notify } from '@/shared/lib/notify';
import { fileService } from '@/features/configuration/services';
import { cn } from '@/shared/lib';
import { useT } from '@/i18n';
import type { NodeRedConfigFormData } from '@/shared/types';
import { FieldLabel } from './FormFields';
import { SETTINGS_KEYS } from '../lib/fieldLabels';

interface ImageUploadProps {
  label: string;
  /** Form field; its settings.js key becomes the terminal label. */
  field?: keyof NodeRedConfigFormData;
  value: string;
  onChange: (url: string) => void;
  type: 'favicon' | 'header' | 'login';
  help?: string;
}

export function ImageUpload({ label, field, value, onChange, type, help }: ImageUploadProps) {
  const { t } = useT();
  const [isUploading, setIsUploading] = useState(false);
  const [preview, setPreview] = useState<string | null>(value || null);
  const inputRef = useRef<HTMLInputElement>(null);

  // Keep the preview in step when the value arrives from the loaded config.
  useEffect(() => {
    setPreview(value || null);
  }, [value]);

  const handleFileChange = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;

    // Validate file type
    if (!file.type.startsWith('image/')) {
      notify.error(undefined, t('configuration:image.notImage'));
      return;
    }

    // Validate file size (max 2MB)
    if (file.size > 2 * 1024 * 1024) {
      const sizeMB = (file.size / 1024 / 1024).toFixed(2);
      notify.error(undefined, t('configuration:image.tooLarge', { size: sizeMB }));
      return;
    }

    setIsUploading(true);

    try {
      const response = await fileService.uploadImage(type, file);
      
      if (response.data.success && response.data.data) {
        const { path, filename } = response.data.data;
        const url = new URL(path, window.location.origin).toString();
        setPreview(url);
        onChange(path);
        notify.success(t('configuration:image.uploaded', { filename }));
      } else {
        notify.error(response.data.error?.message, t('configuration:image.uploadFailed'));
      }
    } catch (error: unknown) {
      notify.error(error, t('configuration:image.uploadFailed'));
    } finally {
      setIsUploading(false);
      // Reset file input
      if (inputRef.current) {
        inputRef.current.value = '';
      }
    }
  };

  const handleRemove = () => {
    setPreview(null);
    onChange('');
    if (inputRef.current) {
      inputRef.current.value = '';
    }
  };

  return (
    <div className="space-y-2">
      <FieldLabel label={label} settingKey={field ? SETTINGS_KEYS[field] : undefined} />
      
      {preview ? (
        <div className="relative group overflow-hidden rounded-box border border-border">
          <img
            src={preview}
            alt={label}
            className={cn(
              "w-full object-cover",
              type === 'favicon' ? 'h-16 w-16' : 'h-32 w-full'
            )}
          />
          <div className="image-overlay">
            <button
              type="button"
              onClick={() => inputRef.current?.click()}
              aria-label={t('configuration:image.replace', { label })}
              className="image-overlay-btn"
            >
              <Upload className="w-4 h-4" />
            </button>
            <button
              type="button"
              onClick={handleRemove}
              aria-label={t('configuration:image.remove', { label })}
              className="image-overlay-btn hover:!bg-error/80"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>
      ) : (
        <button
          type="button"
          onClick={() => inputRef.current?.click()}
          disabled={isUploading}
          className={cn(
            "h-24 w-full rounded-box border-2 border-dashed border-border",
            "flex flex-col items-center justify-center gap-2",
            "text-ds-text-muted hover:border-primary/50 hover:text-base-content",
            "transition-colors disabled:opacity-50 disabled:cursor-not-allowed"
          )}
        >
          {isUploading ? (
            <>
              <Loader2 className="w-6 h-6 animate-spin" />
              <span className="text-sm">{t('configuration:imageUploading')}</span>
            </>
          ) : (
            <>
              <ImageIcon className="w-6 h-6" />
              <span className="text-sm">{t('configuration:imageUploadPrompt')}</span>
            </>
          )}
        </button>
      )}
      
      <input
        ref={inputRef}
        type="file"
        accept="image/*"
        onChange={handleFileChange}
        className="hidden"
      />
      
      {help && <p className="text-xs text-ds-text-muted">{help}</p>}
    </div>
  );
}
