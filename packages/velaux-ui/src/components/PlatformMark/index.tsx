import React from 'react';
import { AiFillLock } from 'react-icons/ai';

import logoMark from '../../assets/KubeVela-01.svg';
import i18n from '../../i18n';
import './index.less';

const why = () => i18n.t('Platform: KubeVela’s own namespace. Only hub admins choose its people.').toString();

/** PlatformLogo is KubeVela's mark, where an icon slot holds one. */
export const PlatformLogo = ({ size = 18 }: { size?: number }) => (
  <img className="platform-logo" src={logoMark} alt="" title={why()} style={{ width: size, height: size }} />
);

/** PlatformLock says the Platform's people are chosen by hub admins. */
export const PlatformLock = ({ size = 12 }: { size?: number }) => (
  <span className="platform-lock" title={why()}>
    <AiFillLock size={size} />
  </span>
);

/** PlatformMark marks the Platform Tenant: KubeVela's own namespace, whose people only hub admins choose. */
export const PlatformMark = ({ size = 18 }: { size?: number }) => (
  <span className="platform-mark">
    <PlatformLogo size={size} />
    <PlatformLock size={Math.max(10, Math.round(size * 0.6))} />
  </span>
);
