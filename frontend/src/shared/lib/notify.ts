import { toast } from 'sonner';
import { errorMessage } from './errorMessage';

/**
 * The one way an action reports its outcome. Success and warning name what
 * changed; an error shows the server's message when there is one and the
 * caller's fallback otherwise, never a bare "request failed".
 */
export const notify = {
  success: (message: string) => toast.success(message),
  warning: (message: string) => toast.warning(message),
  error: (error: unknown, fallback: string) => {
    const detail = error === undefined ? '' : errorMessage(error);
    const generic = !detail || /^Request failed with status code \d+$/.test(detail) || detail === 'Network Error';
    // A fallback written as a sentence loses its full stop before the colon.
    toast.error(generic ? fallback : fallback === detail ? detail : `${fallback.replace(/[.。]$/, '')}: ${detail}`);
  },
};
