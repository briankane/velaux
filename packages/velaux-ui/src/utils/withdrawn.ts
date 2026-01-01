import type { ApplicationEnvStatus, ApplicationStatus, EnvBinding } from '@velaux/data';

// withdrawnAccess is what an application uses that its project may no longer, in the hub's words, or undefined.
export function withdrawnAccess(status?: ApplicationStatus): string | undefined {
  return status?.conditions?.find((c) => c.type === 'AccessWithdrawn' && c.status === 'True')?.message;
}

// withdrawnEnvs are the environments where that is so, titled as the application's pages title them.
export function withdrawnEnvs(
  statuses?: ApplicationEnvStatus[],
  bindings?: Array<Pick<EnvBinding, 'name' | 'alias'>>
): Array<{ name: string; title: string; message: string }> {
  return (statuses || []).flatMap((s) => {
    const message = withdrawnAccess(s.status);
    if (!message) {
      return [];
    }
    const title = bindings?.find((b) => b.name === s.envName)?.alias || s.envName;
    return [{ name: s.envName, title, message }];
  });
}
