import {addAbortSignal} from 'node:stream';
import {Logger} from '@nestjs/common';
import {Consumer} from '@platformatic/kafka';
import {kafkaClientId} from '../core/messaging/kafka.probe.js';
import {stepDispatchValidator} from './step.schema.js';
import type {StepDispatch} from './step.schema.js';

export const agentStepsTopic = 'apelles.agent.steps';

const logger = new Logger('StepConsumer');

export interface StepSubscription {
  brokers: string[];
  groupId: string;
  topic?: string;
}

export interface ConsumeStepsOptions {
  onInvalidMessage?: (reason: string) => void;
}

export function parseStepMessage(
  rawValue: Buffer,
  rawKey: Buffer | null | undefined,
): {ok: true; step: StepDispatch} | {ok: false; reason: string} {
  let payload: unknown;
  try {
    payload = JSON.parse(rawValue.toString('utf8'));
  } catch {
    return {ok: false, reason: 'Kafka 步骤消息不是有效 JSON'};
  }
  const parsed = stepDispatchValidator.validate(payload);
  if (!parsed.ok) {
    return {ok: false, reason: 'Kafka 步骤消息不符合版本 1 契约'};
  }
  if (rawKey?.toString('utf8') !== parsed.value.runId) {
    return {ok: false, reason: 'Kafka 分区键与运行 ID 不一致'};
  }
  return {ok: true, step: parsed.value};
}

/** The handler must resolve only after the step outcome has been durably recorded. */
export async function consumeSteps(
  subscription: StepSubscription,
  handle: (step: StepDispatch, signal: AbortSignal) => Promise<void>,
  signal: AbortSignal,
  options: ConsumeStepsOptions = {},
): Promise<void> {
  signal.throwIfAborted();
  const consumer = new Consumer({
    clientId: kafkaClientId,
    bootstrapBrokers: subscription.brokers,
    groupId: subscription.groupId,
    autocreateTopics: false,
  });
  try {
    const stream = await consumer.consume({
      topics: [subscription.topic ?? agentStepsTopic],
      mode: 'committed',
      fallbackMode: 'earliest',
      autocommit: false,
    });
    addAbortSignal(signal, stream);
    for await (const message of stream) {
      signal.throwIfAborted();
      const parsed = parseStepMessage(message.value, message.key);
      if (!parsed.ok) {
        if (options.onInvalidMessage) {
          options.onInvalidMessage(parsed.reason);
        } else {
          logger.warn(
            `Skipping malformed step message at offset ${String(message.offset)}: ${parsed.reason}`,
          );
        }
        await message.commit();
        continue;
      }
      await handle(parsed.step, signal);
      signal.throwIfAborted();
      await message.commit();
    }
  } finally {
    await consumer.close(true);
  }
}
