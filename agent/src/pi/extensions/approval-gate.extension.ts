import {createHash} from 'node:crypto';
import {
  defineExtension,
  defineSignal,
  hook,
  ToolTask,
} from '@earendil-works/pi-durable';
import {bool, obj, opt, str} from '@earendil-works/pi-schema';

const defaultApprovalTtlMs = 24 * 60 * 60 * 1000;

/**
 * Durable HITL approval signal delivered via `POST /internal/signals/:taskId`
 * to wake a parked `beforeTool` gate with zero process memory footprint.
 */
export const ToolApprovalSignal = defineSignal({
  name: 'apelles.tool-approval',
  version: 1,
  schema: obj({
    allow: bool(),
    reason: opt(str()),
  }),
});

export function computeApprovalKey(toolName: string, args: unknown): string {
  return createHash('sha256')
    .update(`${toolName}:${JSON.stringify(args ?? {})}`, 'utf8')
    .digest('hex')
    .slice(0, 24);
}

export interface ApprovalGatePolicy {
  requiresApproval(toolName: string): boolean;
  readonly ttlMs?: number;
}

/**
 * Pi Durable native HITL approval gate extension:
 * Parks any tool matching `policy.requiresApproval(toolName)` using durable signals
 * before execution so the process can restart safely while awaiting human approval.
 */
export function createApprovalGateExtension(policy: ApprovalGatePolicy) {
  const ttlMs = policy.ttlMs ?? defaultApprovalTtlMs;
  return defineExtension({
    name: 'apelles.approval-gate',
    hooks: [
      hook(ToolTask, {
        beforeTool: async (call, api, context) => {
          if (!policy.requiresApproval(call.name)) {
            return undefined;
          }
          const key = computeApprovalKey(call.name, call.arguments);
          const state = await api.readSignal(ToolApprovalSignal, key, context);
          const until = await api.memo(
            `apelles.approval.until.${key}`,
            api.now() + ttlMs,
            context,
          );
          if (state === undefined) {
            return {
              sleep: {
                signals: [ToolApprovalSignal.key(key)],
                until,
              },
            };
          }
          if (state.kind === 'expired') {
            return {block: `工具 ${call.name} 审批超时，已拒绝执行。`};
          }
          if (!state.value.allow) {
            return {
              block:
                state.value.reason?.trim() ||
                `工具 ${call.name} 未通过人工审批。`,
            };
          }
          return undefined;
        },
      }),
    ],
  });
}
