import {Body, Query} from '@nestjs/common';
import type {JsonSchema} from '@earendil-works/pi-schema';
import {PiSchemaValidationPipe} from '../pipes/pi-schema.pipe.js';

export interface PiValidationOptions {
  readonly coerce?: boolean;
  readonly message?: string;
}

/** Declarative NestJS `@Body` decorator backed natively by `@earendil-works/pi-schema`. */
export function PiBody<S extends JsonSchema>(
  schema: S,
  options?: PiValidationOptions,
): ParameterDecorator {
  return Body(new PiSchemaValidationPipe(schema, options));
}

/** Declarative NestJS `@Query` decorator backed natively by `@earendil-works/pi-schema`. */
export function PiQuery<S extends JsonSchema>(
  schema: S,
  options?: PiValidationOptions,
): ParameterDecorator {
  return Query(new PiSchemaValidationPipe(schema, options));
}
