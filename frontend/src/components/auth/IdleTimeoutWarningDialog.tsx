import * as React from 'react';
import * as DialogPrimitive from '@radix-ui/react-dialog';
import { Clock } from 'lucide-react';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { ICON_STROKE_WIDTH } from '@/components/ui/icon';
import { useAuth } from '@/contexts/AuthContext';

function formatRemainingTime(totalSeconds: number): string {
  const safe = Math.max(0, Math.floor(totalSeconds));
  const mins = Math.floor(safe / 60);
  const secs = safe % 60;
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')}`;
}

export function IdleTimeoutWarningDialog() {
  const { session, warningRemainingSeconds, staySignedIn, logout } = useAuth();
  const [extending, setExtending] = React.useState(false);
  const [signingOut, setSigningOut] = React.useState(false);

  const isOpen = Boolean(session) && warningRemainingSeconds !== null;
  if (!isOpen || warningRemainingSeconds === null) {
    return null;
  }

  const handleStaySignedIn = async () => {
    setExtending(true);
    try {
      await staySignedIn();
    } finally {
      setExtending(false);
    }
  };

  const handleSignOutNow = async () => {
    setSigningOut(true);
    try {
      await logout();
    } finally {
      setSigningOut(false);
    }
  };

  return (
    <Dialog open={true}>
      <DialogPrimitive.Portal>
        <DialogPrimitive.Overlay className="fixed inset-0 z-50 bg-black/50 backdrop-blur-xs" />
        <DialogPrimitive.Content
          role="alertdialog"
          aria-modal="true"
          onEscapeKeyDown={(e) => e.preventDefault()}
          onPointerDownOutside={(e) => e.preventDefault()}
          onInteractOutside={(e) => e.preventDefault()}
          className="fixed top-1/2 left-1/2 z-50 grid w-[calc(100vw-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 gap-4 rounded-lg border border-warning-border bg-card p-5 sm:p-6 shadow-lg"
        >
          <DialogHeader className="pr-0">
            <DialogTitle className="flex items-center gap-2 text-base">
              <Clock className="h-5 w-5 text-warning" strokeWidth={ICON_STROKE_WIDTH} />
              Session Expiring Soon
            </DialogTitle>
            <DialogDescription>
              You have been inactive. To protect your encrypted ERP workspace, you will be signed out
              automatically when the timer reaches zero.
            </DialogDescription>
          </DialogHeader>

          <div
            aria-live="polite"
            className="rounded-md border border-warning-border bg-warning-subtle px-4 py-3 text-center"
          >
            <div className="text-xs font-medium text-muted-foreground">Time remaining before sign-out</div>
            <div className="mt-1 font-mono text-2xl font-semibold tabular-nums text-foreground">
              {formatRemainingTime(warningRemainingSeconds)}
            </div>
          </div>

          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={extending || signingOut}
              onClick={() => void handleSignOutNow()}
            >
              {signingOut ? 'Signing out...' : 'Sign out now'}
            </Button>
            <Button
              type="button"
              disabled={extending || signingOut}
              onClick={() => void handleStaySignedIn()}
            >
              {extending ? 'Extending...' : 'Stay signed in'}
            </Button>
          </DialogFooter>
        </DialogPrimitive.Content>
      </DialogPrimitive.Portal>
    </Dialog>
  );
}
