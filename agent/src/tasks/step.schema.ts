import {compile, lit, obj, str} from '@earendil-works/pi-schema';
import type {Static} from '@earendil-works/pi-schema';

const idSchema = str({minLength: 1, maxLength: 128});

/** References Go-owned state for one Kafka step dispatch. */
export const stepDispatchSchema = obj({
  version: lit(1),
  eventId: idSchema,
  runId: idSchema,
  stepId: idSchema,
});

export const stepDispatchValidator = compile(stepDispatchSchema);

export type StepDispatch = Static<typeof stepDispatchSchema>;
