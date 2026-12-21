import assert from 'node:assert/strict';
import {randomUUID} from 'node:crypto';
import {test} from 'node:test';
import {Admin, Producer} from '@platformatic/kafka';
import {loadConfig} from '#agent/core/config/agent.config';
import {KafkaProbe} from '#agent/core/messaging/kafka.probe';
import {consumeSteps} from '#agent/tasks/step.consumer';

test(
  'a restarted Kafka consumer resumes from the last durable step',
  {timeout: 45_000},
  async () => {
    const config = loadConfig({
      KAFKA_BROKERS: process.env.KAFKA_TEST_BROKERS,
    });
    const {brokers} = config;
    assert.ok(brokers, 'Set KAFKA_TEST_BROKERS to a disposable Kafka broker');
    const topic = 'apelles.test.steps.' + randomUUID();
    const subscription = {topic, groupId: topic, brokers};
    const options = {
      clientId: 'apelles-agent-test',
      bootstrapBrokers: brokers,
    };
    const admin = new Admin(options);
    const producer = new Producer(options);
    const probe = new KafkaProbe(config);
    let created = false;
    try {
      await probe.check();
      await admin.createTopics({topics: [topic], partitions: 1, replicas: 1});
      created = true;
      const events = ['first', 'second', 'third'].map((stepId) => ({
        version: 1,
        eventId: randomUUID(),
        runId: 'test-run',
        stepId,
      }));
      await producer.send({
        messages: events.map((step) => ({
          topic,
          key: Buffer.from(step.runId),
          value: Buffer.from(JSON.stringify(step)),
        })),
      });
      const received: string[] = [];
      for (const failAt of ['second', 'third']) {
        const interrupted = new Error('handler stopped at ' + failAt);
        await assert.rejects(
          consumeSteps(
            subscription,
            async (step) => {
              received.push(step.stepId);
              if (step.stepId === failAt) {
                throw interrupted;
              }
            },
            AbortSignal.timeout(15_000),
          ),
          interrupted,
        );
      }
      assert.deepEqual(received, ['first', 'second', 'second', 'third']);
    } finally {
      try {
        if (created) {
          await admin.deleteTopics({topics: [topic]});
        }
      } finally {
        await Promise.all([
          producer.close(true),
          admin.close(),
          probe.onModuleDestroy(),
        ]);
      }
    }
  },
);
