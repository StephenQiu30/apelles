import assert from 'node:assert/strict';
import {describe, it} from 'node:test';
import {createStorageConformance} from '@earendil-works/pi-durable/testing';
import type {StorageConformanceAssertions} from '@earendil-works/pi-durable/testing';
import {PrismaPg} from '@prisma/adapter-pg';
import pg from 'pg';
import {defaultDatabaseUrl} from '#agent/core/config/agent.config';
import {PrismaClient} from '#agent/generated/prisma/client';
import {PrismaDurableStorage} from '#agent/pi/prisma-durable-storage';
import {resolvePgSchema} from '#agent/prisma/prisma.service';

function isPartialDeepMatch(actual: unknown, expected: unknown): boolean {
  if (Object.is(actual, expected)) {
    return true;
  }
  if (
    expected === null ||
    typeof expected !== 'object' ||
    actual === null ||
    typeof actual !== 'object'
  ) {
    return false;
  }
  if (Array.isArray(expected)) {
    if (!Array.isArray(actual) || actual.length !== expected.length) {
      return false;
    }
    return expected.every((item, idx) => isPartialDeepMatch(actual[idx], item));
  }
  const actualRec = actual as Record<string, unknown>;
  const expectedRec = expected as Record<string, unknown>;
  for (const [key, val] of Object.entries(expectedRec)) {
    if (!(key in actualRec) || !isPartialDeepMatch(actualRec[key], val)) {
      return false;
    }
  }
  return true;
}

const assertions: StorageConformanceAssertions = {
  ok(value, message) {
    assert.ok(value, message);
  },
  strictEqual(actual, expected) {
    assert.strictEqual(actual, expected);
  },
  deepEqual(actual, expected) {
    assert.deepStrictEqual(actual, expected);
  },
  partialDeepEqual(actual, expected) {
    assert.ok(
      isPartialDeepMatch(actual, expected),
      `Expected ${JSON.stringify(actual)} to partially match ${JSON.stringify(expected)}`,
    );
  },
  greaterThan(actual, expected) {
    assert.ok(
      actual > expected,
      `Expected ${String(actual)} to be greater than ${String(expected)}`,
    );
  },
  async rejects(operation, messageIncludes) {
    await assert.rejects(operation, (error: unknown) => {
      assert.ok(error instanceof Error);
      assert.ok(
        error.message.includes(messageIncludes),
        `Expected error "${error.message}" to include "${messageIncludes}"`,
      );
      return true;
    });
  },
};

const databaseUrl =
  process.env.AGENT_DATABASE_URL?.trim() || defaultDatabaseUrl;
const schema = resolvePgSchema(databaseUrl);

const cases = createStorageConformance({
  assertions,
  withStorage: async (use) => {
    const pool = new pg.Pool({connectionString: databaseUrl, max: 4});
    const adapter = new PrismaPg(pool, {schema});
    const prisma = new PrismaClient({adapter});
    await prisma.$connect();
    await prisma.$transaction([
      prisma.durableDocumentRevision.deleteMany(),
      prisma.durableDocument.deleteMany(),
      prisma.durableSubmission.deleteMany(),
      prisma.durableTask.deleteMany(),
      prisma.durableEntry.deleteMany(),
      prisma.agentConversationMeta.deleteMany(),
      prisma.durableConversation.deleteMany(),
      prisma.durableRecordId.deleteMany(),
      prisma.durableMetadata.deleteMany(),
    ]);
    const storage = await PrismaDurableStorage.open(prisma, {
      schema,
      disconnectOnClose: false,
    });
    try {
      await use(storage);
    } finally {
      await storage.close(
        // StorageConformance tests may already have closed storage; close() is idempotent.
        {} as never,
      );
      await prisma.$disconnect();
      await pool.end();
    }
  },
});

describe('PrismaDurableStorage (@earendil-works/pi-durable official conformance suite)', () => {
  for (const testCase of cases) {
    it(testCase.name, {timeout: 30_000}, async () => {
      await testCase.run();
    });
  }
});
