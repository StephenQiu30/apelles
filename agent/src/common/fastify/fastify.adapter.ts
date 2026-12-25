import {FastifyAdapter} from '@nestjs/platform-fastify';

export function createHttpAdapter(): FastifyAdapter {
  return new FastifyAdapter({
    bodyLimit: 256 * 1024,
  });
}
