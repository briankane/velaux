import { Dialog, Input } from '@alifd/next';
import { connect } from 'dva';
import React, { useEffect, useState } from 'react';
import { AiOutlineApartment, AiOutlineCheck, AiOutlineSetting, AiOutlineSwap } from 'react-icons/ai';
import { Link } from 'dva/router';
import { PlatformLock, PlatformLogo, PlatformMark } from '../PlatformMark';

import type { Tenant } from '../../api/tenants';
import { allProjects, projectKey } from '../../utils/currentProject';
import { locale } from '../../utils/locale';
import { switchTenantPath, tenantName } from '../../utils/tenantBase';
import { Translation } from '../Translation';
import './index.less';

type StoreProps = {
  tenants: Tenant[];
  switching: boolean;
  dispatch: (action: any) => void;
};

const fromStore = (store: any) => ({ ...store.tenants });

const label = (t: Tenant) => t.path.join(' / ');

/** activeTenant is the tenant the page is scoped to. */
const activeTenant = (tenants: Tenant[]) => tenants.find((t) => t.name === tenantName());

const switchTo = (name: string) => {
  try {
    // The project picked in one tenant is rarely in the next.
    localStorage.setItem(projectKey, allProjects);
  } catch (e) {
    // A browser that keeps nothing starts on every project anyway.
  }
  window.location.assign(switchTenantPath(window.location.pathname, name));
};

/** TenantLine is the active tenant, shown under the person's name. */
export const TenantLine = connect(fromStore)(({
  tenants,
  dispatch,
  className,
}: StoreProps & { className?: string }) => {
  useEffect(() => {
    dispatch({ type: 'tenants/load' });
  }, [dispatch]);
  const active = activeTenant(tenants);
  if (!active) {
    return null;
  }
  return (
    <span className={className || 'tenant-line'} title={label(active)}>
      {active.platform && <PlatformMark size={12} />}
      {active.alias}
    </span>
  );
});

/** SwitchTenantItem is the profile menu's entry for switching tenant, offered when there is more than one. */
export const SwitchTenantItem = connect(fromStore)(({ tenants, dispatch }: StoreProps) => {
  if (tenants.length < 2) {
    return null;
  }
  return (
    <div className="user-flyout-item" onClick={() => dispatch({ type: 'tenants/set', payload: { switching: true } })}>
      <AiOutlineSwap size={16} />
      <Translation>Switch Tenant</Translation>
    </div>
  );
});

/** TenantSettingsItem opens the settings of the Tenant the page is in. */
export const TenantSettingsItem = connect(fromStore)(({ tenants }: StoreProps) => {
  if (!activeTenant(tenants)) {
    return null;
  }
  return (
    <Link className="user-flyout-item" to="/tenant-settings/overview">
      <AiOutlineSetting size={16} />
      <Translation>Tenant Settings</Translation>
    </Link>
  );
});

/** TenantDialog lists the tenants the person may switch to, searchable once there are several. */
export const TenantDialog = connect(fromStore)(({ tenants, switching, dispatch }: StoreProps) => {
  const [query, setQuery] = useState('');
  const current = tenantName();
  const q = query.trim().toLowerCase();
  const shown = tenants.filter((t) => !q || label(t).toLowerCase().includes(q) || t.name.includes(q));
  const close = () => dispatch({ type: 'tenants/set', payload: { switching: false } });
  const row = (name: string, title: React.ReactNode, sub?: React.ReactNode, platform?: boolean) => (
    <div
      key={name}
      className={'tenant-row' + (name === current ? ' active' : '')}
      onClick={() => (name === current ? close() : switchTo(name))}
    >
      {platform ? <PlatformLogo size={18} /> : <AiOutlineApartment size={18} />}
      <div className="tenant-row-main">
        <div className="tenant-row-title">
          {title}
          {platform && <PlatformLock size={12} />}
        </div>
        {sub && <div className="tenant-row-sub">{sub}</div>}
      </div>
      {name === current && <AiOutlineCheck size={16} />}
    </div>
  );
  return (
    <Dialog
      v2
      visible={switching}
      title={<Translation>Switch Tenant</Translation>}
      locale={locale().Dialog}
      onClose={close}
      footer={false}
      width={520}
    >
      {tenants.length > 6 && (
        <Input
          className="tenant-search"
          placeholder="Search Tenants"
          value={query}
          onChange={(v: string) => setQuery(v)}
          autoFocus
        />
      )}
      <div className="tenant-rows">
        {shown.map((t) =>
          row(
            t.name,
            label(t),
            <span>
              {t.projects.length} <Translation>{t.projects.length === 1 ? 'project' : 'projects'}</Translation>
            </span>,
            t.platform
          )
        )}
      </div>
    </Dialog>
  );
});
