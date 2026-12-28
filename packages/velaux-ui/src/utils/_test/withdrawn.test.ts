import type { ApplicationEnvStatus } from '@velaux/data';
import { expect } from 'chai';

import { withdrawnAccess, withdrawnEnvs } from '../withdrawn';

const at = (envName: string, status: string, message: string) =>
  ({
    envName,
    status: { conditions: [{ type: 'AccessWithdrawn', status, message }] },
  } as unknown as ApplicationEnvStatus);

describe('withdrawn access', () => {
  it('is what a True condition says', () => {
    expect(withdrawnAccess(at('prod', 'True', 'lost eu').status)).to.equal('lost eu');
    expect(withdrawnAccess(at('prod', 'False', 'held').status)).to.equal(undefined);
    expect(withdrawnAccess(undefined)).to.equal(undefined);
  });

  it('names each environment as its page does, leaving out those that lost nothing', () => {
    const statuses = [
      at('shop-dev', 'False', ''),
      at('shop-prod', 'True', 'lost eu'),
      at('shop-qa', 'True', 'lost us'),
      { envName: 'shop-new' } as ApplicationEnvStatus,
    ];
    expect(withdrawnEnvs(statuses, [{ name: 'shop-prod', alias: 'prod' }, { name: 'shop-qa' }])).to.deep.equal([
      { name: 'shop-prod', title: 'prod', message: 'lost eu' },
      { name: 'shop-qa', title: 'shop-qa', message: 'lost us' },
    ]);
    expect(withdrawnEnvs(undefined, undefined)).to.deep.equal([]);
  });
});
