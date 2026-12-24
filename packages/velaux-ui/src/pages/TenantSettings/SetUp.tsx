import { Table } from '@alifd/next';
import React, { useEffect, useState } from 'react';

import { loadSetUp } from '../../api/tenantSettings';
import type { SetUpPlane } from '../../api/tenantSettings';
import { StatusBadge } from '../../components/StatusBadge';
import { Translation } from '../../components/Translation';
import i18n from '../../i18n';
import { locale } from '../../utils/locale';
import { scopeLabels } from '../../utils/planeSets';

const t = (s: string) => i18n.t(s).toString();

/** SetUp lists what the Platform set up for the Tenant, which its admins see and do not change. */
export const SetUp = ({ tenant }: { tenant: string }) => {
  const [planes, setPlanes] = useState<SetUpPlane[]>([]);
  useEffect(() => {
    loadSetUp(tenant)
      .then((r) => setPlanes(r.planes))
      .catch(() => setPlanes([]));
  }, [tenant]);
  if (!planes.length) {
    return null;
  }
  return (
    <div className="tenant-section">
      <div className="tenant-section-head">
        <h3>
          <Translation>Set Up by the Platform</Translation>
        </h3>
      </div>
      <Table dataSource={planes} primaryKey="title" locale={locale().Table}>
        <Table.Column title={t('Name')} dataIndex="title" width={220} />
        <Table.Column
          title={t('Where')}
          cell={(_: any, __: number, p: SetUpPlane) =>
            p.sets
              .map((s) =>
                s.scope === 'tenant' && p.sharedWith ? `${t('Shared With')} ${p.sharedWith}` : t(scopeLabels[s.scope])
              )
              .join(', ')
          }
        />
        <Table.Column title={t('Version')} dataIndex="version" width={120} />
        <Table.Column
          title={t('Status')}
          width={300}
          cell={(_: any, __: number, p: SetUpPlane) =>
            p.notReady?.length ? (
              <>
                <StatusBadge tone="unhealthy" label="Not Ready" />
                {p.notReady.map((x) => (
                  <div key={x}>{x}</div>
                ))}
              </>
            ) : (
              <StatusBadge tone="healthy" label="Healthy" />
            )
          }
        />
      </Table>
    </div>
  );
};
