import {randomUUID} from 'node:crypto';
import {FastifyAdapter} from '@nestjs/platform-fastify';

/**
 * Configures a native Fastify 5 adapter with request-id correlation (`x-request-id`),
 * proxy trust, bounded request payloads, and automatic `x-request-id` echo hook.
 */
export function createHttpAdapter(): FastifyAdapter {
  const adapter = new FastifyAdapter({
    bodyLimit: 256 * 1024,
    trustProxy: true,
    requestIdHeader: 'x-request-id',
    genReqId: () => randomUUID(),
  });
  adapter.getInstance().addHook('onSend', async (request, reply, payload) => {
    reply.header('x-request-id', request.id);
    return payload;
  });
  return adapter;
}
