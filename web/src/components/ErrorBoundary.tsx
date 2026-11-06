// Граница ошибок: падение одной панели не роняет весь UI в чёрный экран.
// Ставится вокруг PreviewPlayer, Timeline, Inspector и поверх всего App.
// С onClose — вокруг модалки: упавшее окно показывает ошибку поверх редактора
// и закрывается, а не уносит с собой таймлайн и превью.
import { Component, type ReactNode } from 'react';
import { t } from '../i18n';

interface Props {
  name: string;
  children: ReactNode;
  onClose?: () => void;
}

interface State {
  error: string | null;
}

export class ErrorBoundary extends Component<Props, State> {
  state: State = { error: null };

  static getDerivedStateFromError(e: unknown): State {
    return { error: e instanceof Error ? e.message : String(e) };
  }

  componentDidCatch(err: unknown): void {
    console.error(`[панель ${this.props.name}]`, err);
  }

  render(): ReactNode {
    if (this.state.error && this.props.onClose) {
      const close = () => {
        this.setState({ error: null });
        this.props.onClose?.();
      };
      return (
        <div className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-24" onClick={close}>
          <div
            className="w-96 rounded-lg border border-edge bg-panel p-4 text-center"
            onClick={(e) => e.stopPropagation()}
          >
            <p className="mb-3 text-xs text-bad">
              {t('err.panelCrash', { name: this.props.name, error: this.state.error })}
            </p>
            <button
              onClick={close}
              className="rounded border border-edge bg-panel2 px-3 py-1 text-xs hover:border-accent"
            >
              {t('common.close')}
            </button>
          </div>
        </div>
      );
    }
    if (this.state.error) {
      return (
        <div className="flex h-full flex-col items-center justify-center gap-2 bg-panel p-4 text-center">
          <p className="text-xs text-bad">
            {t('err.panelCrash', { name: this.props.name, error: this.state.error })}
          </p>
          <button
            onClick={() => this.setState({ error: null })}
            className="rounded border border-edge bg-panel2 px-3 py-1 text-xs hover:border-accent"
          >
            {t('err.panelRetry')}
          </button>
        </div>
      );
    }
    return this.props.children;
  }
}
