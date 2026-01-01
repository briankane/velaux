import React, { useState } from 'react';

import { useActs } from './actions';
import { RestartDialog } from './restart';
import { SkipDialog } from './skip';
import type { Operation } from './types';

// useActing is what the buttons on op need, and the dialogs that those to restart and to skip it open.
export function useActing(op: Operation, reload: () => Promise<void>) {
  const { failure, ...acts } = useActs(op, reload);
  const [asking, setAsking] = useState<'restart' | 'skip'>();
  const close = () => setAsking(undefined);
  return {
    acts,
    // failure is why the last action was refused, unless the dialog that asked for it says so.
    failure: asking ? undefined : failure,
    onRestart: () => setAsking('restart'),
    onSkip: () => setAsking('skip'),
    dialogs: (
      <>
        {asking === 'skip' && <SkipDialog op={op} failure={failure} onSkip={() => acts.ask('skip')} onClose={close} />}
        {asking === 'restart' && (
          <RestartDialog
            op={op}
            failure={failure}
            onRestart={(request) => acts.ask('restart', request)}
            onClose={close}
          />
        )}
      </>
    ),
  };
}
