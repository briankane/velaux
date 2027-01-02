import { assumeRole, decide, endOther, endSessions, loadApprovals, loadSessions } from '../api/sessions';
import type { ApprovalRequest, Approvals, Sessions } from '../api/sessions';
import { allProjects } from '../utils/currentProject';
import { everyProject, hubRoles, nowOpen, offeredRoles } from '../utils/sessions';
import type { AssumableRole, HeldSession } from '../utils/sessions';

// sessions is what the person may assume in any project and over the hub, the sessions they hold or wait on, and the
// assumptions of others waiting for their approval or theirs to end. Somebody let into a project may be in none of their own.
const sessions: any = {
  namespace: 'sessions',
  state: {
    project: '',
    offered: [] as Array<{ project: string; roles: AssumableRole[] }>,
    held: undefined as HeldSession[] | undefined,
    dialog: false,
    approvalsOpen: false,
    requests: [] as ApprovalRequest[],
    others: [] as ApprovalRequest[],
    // changed counts opened and ended sessions, so pages reload what the person may do.
    changed: 0,
  },
  reducers: {
    set(state: any, { payload }: { payload: any }) {
      return { ...state, ...payload };
    },
  },
  effects: {
    *load({ payload }: { payload: string }, { call, put, select }: { call: any; put: any; select: any }) {
      const project = payload || allProjects;
      yield put({ type: 'set', payload: { project } });
      const own = project === allProjects ? hubRoles : project;
      try {
        const [all, here]: Array<Sessions | undefined> = yield Promise.all([
          loadSessions(everyProject),
          loadSessions(own),
        ]);
        const before: { project: string; held?: HeldSession[]; changed: number } = yield select((s: any) => s.sessions);
        if (before.project !== project) {
          return;
        }
        const held = all?.open || [];
        yield put({ type: 'set', payload: { offered: offeredRoles(project, all?.roles, here?.roles), held } });
        if (before.held && nowOpen(before.held) !== nowOpen(held)) {
          // An approval came through, or a session ended: what the person may do changed.
          yield put({ type: 'set', payload: { changed: before.changed + 1 } });
          yield put({ type: 'user/getLoginUserInfo' });
        }
      } catch (e) {
        // A hub with no Tenants has nothing to assume.
      }
    },
    *assume(
      {
        payload,
        callback,
      }: {
        payload: { project: string; role: string; duration?: string; reason?: string; exemption?: boolean };
        callback?: (err?: string) => void;
      },
      { call, put, select }: { call: any; put: any; select: any }
    ) {
      const { project: asked, ...role } = payload;
      try {
        const result: Sessions = yield call(assumeRole, asked, role);
        const { project, held, changed } = yield select((s: any) => s.sessions);
        const others = (held || []).filter((o: HeldSession) => o.project !== asked);
        const now = (result?.open || []).filter((o) => o.project === asked);
        yield put({ type: 'set', payload: { held: [...others, ...now], dialog: false, changed: changed + 1 } });
        yield put.resolve({ type: 'user/getLoginUserInfo' });
        if (asked !== hubRoles && project !== allProjects && now.some((o) => o.phase === 'Open')) {
          yield put({ type: 'currentProject/setProject', payload: asked });
        }
        callback?.();
      } catch (e: any) {
        callback?.(e?.Message || 'The hub refused the session');
      }
    },
    *end({ payload }: { payload: string }, { call, put, select }: { call: any; put: any; select: any }) {
      yield call(endSessions, payload);
      const { held, changed } = yield select((s: any) => s.sessions);
      const rest = (held || []).filter((o: HeldSession) => o.project !== payload);
      yield put({ type: 'set', payload: { held: rest, changed: changed + 1 } });
      yield put({ type: 'user/getLoginUserInfo' });
    },
    *loadApprovals(_: any, { call, put }: { call: any; put: any }) {
      try {
        const result: Approvals = yield call(loadApprovals);
        yield put({ type: 'set', payload: { requests: result?.requests || [], others: result?.open || [] } });
      } catch (e) {
        // Without tenancy there is nothing to approve.
      }
    },
    *decide(
      { payload }: { payload: { id: string; decision: 'Approve' | 'Deny' } },
      { call, put }: { call: any; put: any }
    ) {
      const result: Approvals = yield call(decide, payload.id, payload.decision);
      yield put({ type: 'set', payload: { requests: result?.requests || [], others: result?.open || [] } });
    },
    *endOther({ payload }: { payload: string }, { call, put }: { call: any; put: any }) {
      const result: Approvals = yield call(endOther, payload);
      yield put({ type: 'set', payload: { requests: result?.requests || [], others: result?.open || [] } });
    },
  },
};

export default sessions;
