/** shortDuration writes a Go duration as people do: 15m0s as 15m, 24h0m0s as 24h, 1h30m0s as 1h30m. */
export function shortDuration(d?: string): string {
  if (!d) {
    return '';
  }
  const out = d.replace(/([hm])0s$/, '$1').replace(/h0m$/, 'h');
  return out || d;
}
