import type { PreviewChange } from './types';

export const countOf = (changes: PreviewChange[], ...what: Array<PreviewChange['what']>) =>
  changes.filter((c) => what.includes(c.what)).reduce((n, c) => n + c.clusters, 0);

// lostWith is what is said of the data on the clusters that a rollout replaces, or nothing where none of it goes.
export function lostWith(changes: PreviewChange[]): string | undefined {
  const [gone, all] = [changes.filter((c) => c.deletesData), changes].map((of) => countOf(of, 'replaced'));
  if (!gone) {
    return undefined;
  }
  return gone === all ? 'Data on them will be lost.' : 'Data on those whose pool deletes it will be lost.';
}
