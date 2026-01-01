import { Button } from '@alifd/next';
import React, { useEffect, useState } from 'react';

import { listClusterApplications } from '../../api/clusterInfra';
import { Translation } from '../../components/Translation';
import { HookFirst } from '../TenantSettings/Removal';
import { EditDialog } from './editing';
import { asPerson, DeleteSetup, may } from './setup';
import type { Person } from './setup';
import { t } from './shared';
import type { FleetCluster } from './types';

const Delete = ({ c, onClose }: { c: FleetCluster; onClose: () => void }) => {
  const { name } = c.metadata;
  const keeps = c.spec.deletionPolicy === 'orphan';
  const [on, setOn] = useState<string[] | undefined>(keeps ? [] : undefined);
  useEffect(() => {
    if (keeps) {
      return;
    }
    listClusterApplications(name)
      .then((r) => {
        const seen = (r?.applications || []).map((a) => a.alias || a.name);
        setOn(r?.hidden ? [...seen, `${t('Applications outside your projects')}: ${r.hidden}`] : seen);
      })
      // The server looks too.
      .catch(() => setOn([]));
  }, [keeps, name]);
  if (on?.length) {
    return (
      <EditDialog
        title={`${t('Delete')} ${name}?`}
        ok="Close"
        cancel={null}
        width={560}
        onSave={() => Promise.resolve()}
        onClose={onClose}
      >
        <div className="ci-wide op-line tone-suspended ci-in-dialog">
          {t('Remove the applications on this cluster first:')} {on.join(', ')}
        </div>
      </EditDialog>
    );
  }
  return (
    <DeleteSetup
      of="clusters"
      metadata={c.metadata}
      list="/clusters"
      disabled={!on}
      first={<HookFirst name={name} hook={c.removalHook} />}
      onClose={onClose}
    >
      {t(
        keeps
          ? 'The cluster will keep running. KubeVela will no longer manage it.'
          : 'The cluster and everything on it will be deleted.'
      )}
    </DeleteSetup>
  );
};

// DeleteCluster deletes a cluster that its blueprint made. A pool settles which of its own go.
export const DeleteCluster = asPerson(({ c, userInfo }: { c: FleetCluster } & Person) => {
  const [open, setOpen] = useState(false);
  return c.spec.mode === 'provision' && !c.pool && !c.metadata.deleting && may('delete', userInfo) ? (
    <>
      <Button onClick={() => setOpen(true)}>
        <Translation>Delete</Translation>
      </Button>
      {open && <Delete c={c} onClose={() => setOpen(false)} />}
    </>
  ) : null;
});
