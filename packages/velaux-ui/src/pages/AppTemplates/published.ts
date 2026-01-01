import { Message } from '@alifd/next';

import i18n from '../../i18n';

// publishedMessage says a version was published, or that the hub is still at it.
export const publishedMessage = (made: { version: string; pending?: boolean }) =>
  made.pending
    ? Message.notice(i18n.t('The hub is still checking version {{version}}', { version: made.version }).toString())
    : Message.success(i18n.t('Version {{version}} is published', { version: made.version }).toString());
