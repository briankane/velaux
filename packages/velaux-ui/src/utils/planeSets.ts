import type { PlaneSets } from '../api/tenantSettings';

/** scopeLabels say how often each scope of a plane is set up. */
export const scopeLabels: Record<PlaneSets['scope'], string> = {
  tenant: 'Once',
  project: 'Each Project',
  destination: 'Each Destination',
};
