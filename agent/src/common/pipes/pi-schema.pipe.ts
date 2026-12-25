import {BadRequestException} from '@nestjs/common';
import type {PipeTransform} from '@nestjs/common';
import {CoercingValidator, compile} from '@earendil-works/pi-schema';
import type {JsonSchema, Static, Validator} from '@earendil-works/pi-schema';

/**
 * Native NestJS `PipeTransform` powered directly by `@earendil-works/pi-schema`,
 * replacing ad-hoc Zod parsing inside controllers.
 */
export class PiSchemaValidationPipe<
  S extends JsonSchema,
> implements PipeTransform<unknown, Static<S>> {
  private readonly validator:
    CoercingValidator<Static<S>> | Validator<Static<S>>;

  constructor(
    schema: S,
    private readonly options: {
      readonly coerce?: boolean;
      readonly message?: string;
    } = {},
  ) {
    this.validator = options.coerce
      ? compile(schema, {coerce: true})
      : compile(schema);
  }

  transform(value: unknown): Static<S> {
    const result =
      this.validator instanceof CoercingValidator
        ? this.validator.parse(value)
        : this.validator.validate(value);
    if (!result.ok) {
      const details = result.errors.map((err) => ({
        path: err.path || '$',
        message: err.message,
      }));
      throw new BadRequestException({
        error: this.options.message ?? '请求参数校验失败',
        details,
      });
    }
    return result.value;
  }
}
