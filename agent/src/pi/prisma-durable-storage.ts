import type {Context} from '@earendil-works/chord/context';
import {apply} from '@earendil-works/chord/delta';
import type {Op} from '@earendil-works/chord/delta';
import type {JsonValue} from '@earendil-works/chord/json';
import {StorageRequestError} from '@earendil-works/pi-durable';
import type {
  CommitResult,
  ConversationId,
  ConversationQuery,
  ConversationRecord,
  Cursor,
  DocumentAddress,
  DocumentContent,
  DocumentCopySource,
  DocumentCreate,
  DocumentId,
  DocumentPoint,
  DocumentQuery,
  DocumentRecord,
  EntryId,
  EntryQuery,
  EntryRecord,
  Id,
  JsonObject,
  Page,
  ScanOrder,
  Seq,
  Storage,
  StorageWrite,
  StoredDocument,
  SubmissionId,
  SubmissionQuery,
  SubmissionRecord,
  TaskId,
  TaskQuery,
  TaskRecord,
} from '@earendil-works/pi-durable';
import {Prisma} from '../generated/prisma/client.js';
import type {
  DurableDocRevisionKind,
  DurableDocScopeKind,
  DurableRecordType,
  DurableSubmissionStatus,
  DurableTaskStatus,
  PrismaClient,
} from '../generated/prisma/client.js';

type StoredTask = TaskRecord<JsonValue, JsonValue, JsonValue>;

interface StoredEntryResult {
  readonly entry: EntryRecord;
  readonly commitSeq: Seq;
}

interface AddressParts {
  readonly kind: string;
  readonly scopeKind: DurableDocScopeKind;
  readonly ownerId: number;
  readonly family: boolean;
  readonly keyValue: string;
}

interface DocumentAction {
  create?: DocumentCreate;
  copy?: DocumentCopySource;
  content?: DocumentContent;
  retire: boolean;
}

interface PendingConversationRow {
  id: bigint;
  ownerConversationId: bigint | null;
  ownerTaskId: bigint | null;
  record: string;
}

interface PendingEntryRow {
  id: bigint;
  conversationId: bigint;
  head: bigint | null;
  commitSeq: bigint;
  record: string;
}

interface PendingTaskRow {
  id: bigint;
  conversationId: bigint;
  kind: string;
  status: DurableTaskStatus;
  abortRequested: boolean;
  background: boolean;
  record: string;
}

interface PendingSubmissionRow {
  id: bigint;
  conversationId: bigint;
  requestId: string | null;
  status: DurableSubmissionStatus;
  record: string;
}

interface PendingRevisionRow {
  documentId: bigint;
  seq: bigint;
  kind: DurableDocRevisionKind;
  version: number;
  content: string;
}

type PrismaTx = Prisma.TransactionClient;

const maxSafeBigInt = BigInt(Number.MAX_SAFE_INTEGER);

function encodeJson(value: unknown): string {
  return JSON.stringify(value);
}

function decodeJson<T>(raw: string): T {
  return JSON.parse(raw) as T;
}

function asId<I extends Id<string>>(value: number): I {
  return value as unknown as I;
}

function asSeq(value: number): Seq {
  return value as unknown as Seq;
}

function scopeColumns(scope: DocumentAddress['scope']): {
  scopeKind: DurableDocScopeKind;
  ownerId: number;
} {
  switch (scope.kind) {
    case 'session':
      return {scopeKind: 'session', ownerId: 0};
    case 'conversation':
      return {scopeKind: 'conversation', ownerId: scope.conversationId};
    case 'task':
      return {scopeKind: 'task', ownerId: scope.taskId};
  }
}

function addressParts(address: DocumentAddress): AddressParts {
  const scope = scopeColumns(address.scope);
  return {
    kind: address.kind,
    scopeKind: scope.scopeKind,
    ownerId: scope.ownerId,
    family: address.key !== undefined,
    keyValue: address.key ?? '',
  };
}

function addressColumnsKey(
  kind: string,
  scopeKind: string,
  ownerId: number,
  family: boolean,
  keyValue: string,
): string {
  return JSON.stringify([kind, scopeKind, ownerId, family ? 1 : 0, keyValue]);
}

function addressKey(address: DocumentAddress): string {
  const parts = addressParts(address);
  return addressColumnsKey(
    parts.kind,
    parts.scopeKind,
    parts.ownerId,
    parts.family,
    parts.keyValue,
  );
}

function isCurrentOnly(record: DocumentRecord): boolean {
  return record.scope.kind !== 'conversation' || record.history === 'latest';
}

function isAliveAt(record: DocumentRecord, at: DocumentPoint): boolean {
  if (at === 'current') {
    return record.retiredAt === undefined;
  }
  return (
    record.createdAt <= at &&
    (record.retiredAt === undefined || at < record.retiredAt)
  );
}

function claimOf(
  write: StorageWrite,
): {id: number; table: DurableRecordType} | undefined {
  switch (write.type) {
    case 'conversation':
    case 'entry':
    case 'task':
    case 'submission':
      return {id: write.value.id, table: write.type};
    case 'document.create':
    case 'document.copy':
      return {id: write.record.id, table: 'document'};
    case 'document.change':
    case 'document.retire':
      return undefined;
  }
}

function scanStart(
  requested: ScanOrder | undefined,
  cursor: Cursor | undefined,
  fallback: ScanOrder,
): {order: ScanOrder; after: number | undefined} {
  if (
    requested !== undefined &&
    requested !== 'ascending' &&
    requested !== 'descending'
  ) {
    throw new StorageRequestError(`Invalid scan order: ${String(requested)}`);
  }
  if (cursor === undefined) {
    return {order: requested ?? fallback, after: undefined};
  }
  const {after, order: stored} = cursor;
  if (typeof after !== 'number' || !Number.isSafeInteger(after)) {
    throw new StorageRequestError('Invalid storage cursor');
  }
  if (
    stored !== undefined &&
    stored !== 'ascending' &&
    stored !== 'descending'
  ) {
    throw new StorageRequestError('Invalid storage cursor');
  }
  const order = stored ?? fallback;
  if (requested !== undefined && requested !== order) {
    throw new StorageRequestError(
      `The cursor continues a ${order} scan; the query asks for ${requested}`,
    );
  }
  return {order, after};
}

function cursorId(cursor: Cursor | undefined): number | undefined {
  const after = cursor?.after;
  if (after === undefined) {
    return undefined;
  }
  if (typeof after !== 'number' || !Number.isSafeInteger(after)) {
    throw new StorageRequestError('Invalid storage cursor');
  }
  return after;
}

function buildPage<T extends {readonly id: Id<string>}>(
  values: readonly T[],
  limit: number,
  order: ScanOrder = 'ascending',
): Page<T, Cursor> {
  const items = values.slice(0, limit);
  const last = items.at(-1);
  if (values.length <= limit || last === undefined) {
    return {items};
  }
  return {items, next: {after: last.id, order}};
}

function prepareDocumentActions(
  writes: readonly StorageWrite[],
): Map<DocumentId, DocumentAction> {
  const actions = new Map<DocumentId, DocumentAction>();
  for (const write of writes) {
    if (
      write.type !== 'document.create' &&
      write.type !== 'document.copy' &&
      write.type !== 'document.change' &&
      write.type !== 'document.retire'
    ) {
      continue;
    }
    const id =
      write.type === 'document.create' || write.type === 'document.copy'
        ? write.record.id
        : write.id;
    let action = actions.get(id);
    if (action === undefined) {
      action = {retire: false};
      actions.set(id, action);
    }
    switch (write.type) {
      case 'document.create':
        if (
          action.create !== undefined ||
          action.content !== undefined ||
          action.copy !== undefined
        ) {
          throw new Error(`Document ${id} has more than one content command`);
        }
        action.create = write.record;
        action.content = write.content;
        break;
      case 'document.copy':
        if (
          action.create !== undefined ||
          action.content !== undefined ||
          action.copy !== undefined
        ) {
          throw new Error(`Document ${id} has more than one content command`);
        }
        action.create = write.record;
        action.copy = write.source;
        break;
      case 'document.change':
        if (action.content !== undefined || action.copy !== undefined) {
          throw new Error(`Document ${id} has more than one content command`);
        }
        action.content = write.content;
        break;
      case 'document.retire':
        if (action.retire) {
          throw new Error(`Document ${id} is retired more than once`);
        }
        action.retire = true;
        break;
    }
  }
  return actions;
}

class CommitState {
  private readonly recordIds: Map<number, DurableRecordType>;
  private readonly documents: Map<number, DocumentRecord>;
  private readonly versions: Map<number, number>;
  private readonly current: Map<string, number | undefined>;

  constructor(
    recordIds: Map<number, DurableRecordType>,
    documents: Map<number, DocumentRecord>,
    versions: Map<number, number>,
    current: Map<string, number | undefined>,
  ) {
    this.recordIds = recordIds;
    this.documents = documents;
    this.versions = versions;
    this.current = current;
  }

  static async read(
    tx: PrismaTx,
    batches: readonly (readonly StorageWrite[])[],
  ): Promise<CommitState> {
    const ids = new Set<number>();
    const documentIds = new Set<number>();
    const deltaIds = new Set<number>();
    const addresses = new Map<string, AddressParts>();

    for (const writes of batches) {
      for (const write of writes) {
        const claim = claimOf(write);
        if (claim !== undefined) {
          ids.add(claim.id);
        }
        switch (write.type) {
          case 'document.create':
          case 'document.copy':
            documentIds.add(write.record.id);
            addresses.set(addressKey(write.record), addressParts(write.record));
            break;
          case 'document.change':
            documentIds.add(write.id);
            if (write.content.kind === 'delta') {
              deltaIds.add(write.id);
            }
            break;
          case 'document.retire':
            documentIds.add(write.id);
            break;
          default:
            break;
        }
      }
    }

    const recordIds = new Map<number, DurableRecordType>();
    if (ids.size > 0) {
      const rows = await tx.durableRecordId.findMany({
        where: {id: {in: [...ids].map(BigInt)}},
        select: {id: true, recordType: true},
      });
      for (const row of rows) {
        recordIds.set(Number(row.id), row.recordType);
      }
    }

    const documents = new Map<number, DocumentRecord>();
    if (documentIds.size > 0) {
      const rows = await tx.durableDocument.findMany({
        where: {id: {in: [...documentIds].map(BigInt)}},
        select: {record: true},
      });
      for (const row of rows) {
        const record = decodeJson<DocumentRecord>(row.record);
        documents.set(record.id, record);
      }
    }

    const versions = new Map<number, number>();
    if (deltaIds.size > 0) {
      const latestRevs = await tx.durableDocumentRevision.findMany({
        where: {documentId: {in: [...deltaIds].map(BigInt)}},
        distinct: ['documentId'],
        orderBy: [{documentId: 'asc'}, {seq: 'desc'}],
        select: {documentId: true, version: true},
      });
      for (const row of latestRevs) {
        versions.set(Number(row.documentId), row.version);
      }
    }

    const current = new Map<string, number | undefined>();
    for (const key of addresses.keys()) {
      current.set(key, undefined);
    }
    if (addresses.size > 0) {
      const orConditions = [...addresses.values()].map((part) => ({
        kind: part.kind,
        scopeKind: part.scopeKind,
        ownerId: BigInt(part.ownerId),
        family: part.family,
        keyValue: part.keyValue,
        retiredAt: null,
      }));
      const liveDocs = await tx.durableDocument.findMany({
        where: {OR: orConditions},
        select: {
          id: true,
          kind: true,
          scopeKind: true,
          ownerId: true,
          family: true,
          keyValue: true,
        },
      });
      for (const row of liveDocs) {
        current.set(
          addressColumnsKey(
            row.kind,
            row.scopeKind,
            Number(row.ownerId),
            row.family,
            row.keyValue,
          ),
          Number(row.id),
        );
      }
    }

    return new CommitState(recordIds, documents, versions, current);
  }

  check(
    writes: readonly StorageWrite[],
    actions: ReadonlyMap<DocumentId, DocumentAction>,
  ): void {
    this.checkIds(writes);
    this.checkDocuments(actions);
  }

  apply(
    writes: readonly StorageWrite[],
    actions: ReadonlyMap<DocumentId, DocumentAction>,
    seq: Seq,
  ): void {
    for (const write of writes) {
      const claim = claimOf(write);
      if (claim !== undefined) {
        this.recordIds.set(claim.id, claim.table);
      }
    }
    for (const [id, action] of actions) {
      if (action.create !== undefined) {
        const record: DocumentRecord = {
          ...action.create,
          createdAt: seq,
          ...(action.retire ? {retiredAt: seq} : {}),
        };
        this.documents.set(id, record);
        if (!action.retire) {
          this.current.set(addressKey(record), id);
        }
      } else if (action.retire) {
        const existing = this.documents.get(id);
        if (existing === undefined) {
          throw new Error(`Unknown document: ${id}`);
        }
        const record: DocumentRecord = {...existing, retiredAt: seq};
        this.documents.set(id, record);
        const key = addressKey(record);
        if (this.current.get(key) === id) {
          this.current.set(key, undefined);
        }
      }
      if (action.content !== undefined) {
        this.versions.set(id, action.content.version);
      }
    }
  }

  document(id: DocumentId): DocumentRecord {
    const record = this.documents.get(id);
    if (record === undefined) {
      throw new Error(`Document ${id} missing from commit state`);
    }
    return record;
  }

  private checkIds(writes: readonly StorageWrite[]): void {
    const claimed = new Map<number, DurableRecordType>();
    for (const write of writes) {
      const claim = claimOf(write);
      if (claim === undefined) {
        continue;
      }
      const {id, table} = claim;
      const existing = this.recordIds.get(id);
      const earlier = claimed.get(id);
      if (
        table === 'conversation' ||
        table === 'entry' ||
        table === 'document'
      ) {
        if (existing !== undefined) {
          throw new Error(`ID ${id} already belongs to ${existing}`);
        }
        if (earlier !== undefined) {
          throw new Error(`ID ${id} is written more than once`);
        }
      } else {
        if (existing !== undefined && existing !== table) {
          throw new Error(`ID ${id} already belongs to ${existing}`);
        }
        if (earlier !== undefined && earlier !== table) {
          throw new Error(`ID ${id} is written as two record types`);
        }
      }
      claimed.set(id, table);
    }
  }

  private checkDocuments(
    actions: ReadonlyMap<DocumentId, DocumentAction>,
  ): void {
    const liveCounts = new Map<string, number>();
    for (const [id, action] of actions) {
      if (action.copy !== undefined && actions.has(action.copy.id)) {
        throw new Error(
          `Document copy ${id} source is changed in the copy batch`,
        );
      }
      const existing = this.documents.get(id);
      if (action.create === undefined && existing === undefined) {
        throw new Error(`Unknown document: ${id}`);
      }
      if (action.create !== undefined && existing !== undefined) {
        throw new Error(`Document ${id} already exists`);
      }
      if (existing?.retiredAt !== undefined) {
        throw new Error(`Document ${id} is retired`);
      }
      if (action.content?.kind === 'delta') {
        const previous = this.versions.get(id);
        if (previous === undefined) {
          throw new Error(`Document ${id} delta has no base`);
        }
        if (previous !== action.content.version) {
          throw new Error(`Document ${id} version transition requires a base`);
        }
      }
      if (action.create === undefined && !action.retire) {
        continue;
      }
      const target = action.create ?? existing;
      if (target === undefined) {
        continue;
      }
      const key = addressKey(target);
      let live = liveCounts.get(key);
      if (live === undefined) {
        live = this.current.get(key) === undefined ? 0 : 1;
      }
      if (action.retire && existing !== undefined) {
        live--;
      }
      if (action.create !== undefined && !action.retire) {
        live++;
      }
      liveCounts.set(key, live);
    }
    for (const live of liveCounts.values()) {
      if (live > 1) {
        throw new Error('Document address already has a current incarnation');
      }
    }
  }
}

class PendingWrites {
  private readonly recordIds = new Map<number, DurableRecordType>();
  private readonly conversations: PendingConversationRow[] = [];
  private readonly entries: PendingEntryRow[] = [];
  private readonly tasks = new Map<number, PendingTaskRow>();
  private readonly submissions = new Map<number, PendingSubmissionRow>();
  private readonly documents = new Map<number, DocumentRecord>();
  private readonly cleared = new Set<number>();
  private readonly revisions = new Map<number, PendingRevisionRow[]>();

  add(
    writes: readonly StorageWrite[],
    actions: ReadonlyMap<DocumentId, DocumentAction>,
    seq: Seq,
    state: CommitState,
  ): void {
    for (const write of writes) {
      this.addWrite(write, seq);
    }
    for (const [id, action] of actions) {
      this.addDocument(id, action, seq, state.document(id));
    }
  }

  private addWrite(write: StorageWrite, seq: Seq): void {
    const claim = claimOf(write);
    if (claim !== undefined) {
      this.recordIds.set(claim.id, claim.table);
    }
    switch (write.type) {
      case 'conversation':
        this.conversations.push({
          id: BigInt(write.value.id),
          ownerConversationId:
            write.value.owner?.conversationId !== undefined
              ? BigInt(write.value.owner.conversationId)
              : null,
          ownerTaskId:
            write.value.owner?.taskId !== undefined
              ? BigInt(write.value.owner.taskId)
              : null,
          record: encodeJson(write.value),
        });
        break;
      case 'entry':
        this.entries.push({
          id: BigInt(write.value.id),
          conversationId: BigInt(write.value.conversationId),
          head:
            write.value.head !== undefined ? BigInt(write.value.head) : null,
          commitSeq: BigInt(seq),
          record: encodeJson(write.value),
        });
        break;
      case 'task':
        this.tasks.set(write.value.id, {
          id: BigInt(write.value.id),
          conversationId: BigInt(write.value.conversationId),
          kind: write.value.kind,
          status: write.value.state.status as DurableTaskStatus,
          abortRequested: write.value.abortRequested,
          background: write.value.background,
          record: encodeJson(write.value),
        });
        break;
      case 'submission':
        this.submissions.set(write.value.id, {
          id: BigInt(write.value.id),
          conversationId: BigInt(write.value.conversationId),
          requestId: write.value.requestId ?? null,
          status: write.value.status as DurableSubmissionStatus,
          record: encodeJson(write.value),
        });
        break;
      default:
        break;
    }
  }

  private addDocument(
    id: DocumentId,
    action: DocumentAction,
    seq: Seq,
    record: DocumentRecord,
  ): void {
    if (action.create !== undefined || action.retire) {
      this.documents.set(id, record);
    }
    const content = action.content;
    if (content !== undefined) {
      if (content.kind === 'base' && isCurrentOnly(record)) {
        this.clear(id);
      }
      const payload =
        content.kind === 'base'
          ? encodeJson(content.value)
          : encodeJson(content.ops);
      let list = this.revisions.get(id);
      if (list === undefined) {
        list = [];
        this.revisions.set(id, list);
      }
      list.push({
        documentId: BigInt(id),
        seq: BigInt(seq),
        kind: content.kind,
        version: content.version,
        content: payload,
      });
    }
    if (action.retire && isCurrentOnly(record)) {
      this.clear(id);
    }
  }

  private clear(id: number): void {
    this.cleared.add(id);
    this.revisions.delete(id);
  }

  async flush(tx: PrismaTx): Promise<void> {
    if (this.recordIds.size > 0) {
      await tx.durableRecordId.createMany({
        data: [...this.recordIds].map(([id, recordType]) => ({
          id: BigInt(id),
          recordType,
        })),
        skipDuplicates: true,
      });
    }

    if (this.conversations.length > 0) {
      await tx.durableConversation.createMany({data: this.conversations});
    }

    if (this.entries.length > 0) {
      await tx.durableEntry.createMany({data: this.entries});
    }

    for (const task of this.tasks.values()) {
      await tx.durableTask.upsert({
        where: {id: task.id},
        create: task,
        update: {
          conversationId: task.conversationId,
          kind: task.kind,
          status: task.status,
          abortRequested: task.abortRequested,
          background: task.background,
          record: task.record,
        },
      });
    }

    for (const sub of this.submissions.values()) {
      await tx.durableSubmission.upsert({
        where: {id: sub.id},
        create: sub,
        update: {
          conversationId: sub.conversationId,
          requestId: sub.requestId,
          status: sub.status,
          record: sub.record,
        },
      });
    }

    for (const doc of this.documents.values()) {
      const parts = addressParts(doc);
      const recordJson = encodeJson(doc);
      await tx.durableDocument.upsert({
        where: {id: BigInt(doc.id)},
        create: {
          id: BigInt(doc.id),
          kind: parts.kind,
          family: parts.family,
          keyValue: parts.keyValue,
          scopeKind: parts.scopeKind,
          ownerId: BigInt(parts.ownerId),
          createdAt: BigInt(doc.createdAt),
          retiredAt: doc.retiredAt !== undefined ? BigInt(doc.retiredAt) : null,
          record: recordJson,
        },
        update: {
          retiredAt: doc.retiredAt !== undefined ? BigInt(doc.retiredAt) : null,
          record: recordJson,
        },
      });
    }

    if (this.cleared.size > 0) {
      await tx.durableDocumentRevision.deleteMany({
        where: {documentId: {in: [...this.cleared].map(BigInt)}},
      });
    }

    const allRevisions = [...this.revisions.values()].flat();
    if (allRevisions.length > 0) {
      await tx.durableDocumentRevision.createMany({data: allRevisions});
    }

    this.recordIds.clear();
    this.conversations.length = 0;
    this.entries.length = 0;
    this.tasks.clear();
    this.submissions.clear();
    this.documents.clear();
    this.cleared.clear();
    this.revisions.clear();
  }
}

export interface PrismaDurableStorageOptions {
  /** PostgreSQL schema name (validated identifier, defaults to `agent`). */
  readonly schema?: string;
  /** Whether `close()` should also invoke `prisma.$disconnect()`. Defaults to `false` when shared via NestJS DI. */
  readonly disconnectOnClose?: boolean;
}

/**
 * Native PostgreSQL implementation of `@earendil-works/pi-durable`'s `Storage`
 * contract built directly on Prisma 7 (`@prisma/adapter-pg`).
 */
export class PrismaDurableStorage implements Storage {
  private readonly prisma: PrismaClient;
  private readonly schema: string;
  private readonly disconnectOnClose: boolean;
  private nextId: number;
  private closed = false;
  private closing?: Promise<void>;
  private admittedReads = 0;
  private readsDrained?: () => void;

  private constructor(
    prisma: PrismaClient,
    schema: string,
    nextId: number,
    disconnectOnClose: boolean,
  ) {
    this.prisma = prisma;
    this.schema = schema;
    this.nextId = nextId;
    this.disconnectOnClose = disconnectOnClose;
  }

  /** Initializes singleton metadata row and loads the global monotonic ID cursor. */
  static async open(
    prisma: PrismaClient,
    options: PrismaDurableStorageOptions = {},
  ): Promise<PrismaDurableStorage> {
    const schema = options.schema ?? 'agent';
    if (!/^[a-zA-Z_][a-zA-Z0-9_]*$/.test(schema)) {
      throw new Error(`Invalid PostgreSQL schema name: ${schema}`);
    }
    const meta = await prisma.durableMetadata.upsert({
      where: {singleton: 1},
      create: {singleton: 1, nextId: 2n, nextSeq: 1n},
      update: {},
    });
    return new PrismaDurableStorage(
      prisma,
      schema,
      Number(meta.nextId),
      options.disconnectOnClose ?? false,
    );
  }

  async commit(
    batches: readonly (readonly StorageWrite[])[],
    receive: (index: number, seq: Seq) => void,
    _context: Context,
  ): Promise<CommitResult> {
    this.assertOpen();
    const seqs: Seq[] = [];
    let refused: {error: unknown} | undefined;
    let candidateNextId = this.nextId;

    await this.prisma.$transaction(
      async (tx) => {
        const metaRows = await tx.$queryRawUnsafe<
          Array<{next_id: bigint; next_seq: bigint}>
        >(
          `SELECT next_id, next_seq FROM "${this.schema}"."durable_metadata" WHERE singleton = 1 FOR UPDATE`,
        );
        const metaRow = metaRows[0];
        if (metaRow === undefined) {
          throw new Error('Durable metadata row is missing');
        }
        let nextSeq = Number(metaRow.next_seq);
        const state = await CommitState.read(tx, batches);
        const pending = new PendingWrites();

        for (const writes of batches) {
          const checked = await this.checkBatch(tx, state, pending, writes);
          if (checked.kind === 'refused') {
            refused = {error: checked.refused};
            break;
          }
          const seq = asSeq(nextSeq++);
          state.apply(writes, checked.actions, seq);
          pending.add(writes, checked.actions, seq, state);
          seqs.push(seq);
          candidateNextId = Math.max(
            candidateNextId,
            this.candidateNextId(writes),
          );
        }

        await pending.flush(tx);
        if (seqs.length > 0) {
          const persistedNextId = Math.max(
            Number(metaRow.next_id),
            candidateNextId,
          );
          await tx.durableMetadata.update({
            where: {singleton: 1},
            data: {
              nextId: BigInt(persistedNextId),
              nextSeq: BigInt(nextSeq),
            },
          });
        }
      },
      {maxWait: 10_000, timeout: 30_000},
    );

    this.nextId = Math.max(this.nextId, candidateNextId);
    for (const [index, seq] of seqs.entries()) {
      receive(index, seq);
    }
    return refused === undefined
      ? {kind: 'stored', stored: seqs.length}
      : {kind: 'refused', stored: seqs.length, refused: refused.error};
  }

  async mintId<I extends Id<string>>(): Promise<I> {
    this.assertOpen();
    if (!Number.isSafeInteger(this.nextId)) {
      throw new Error('ID space is exhausted');
    }
    return asId<I>(this.nextId++);
  }

  async conversation(
    id: ConversationId,
    _context: Context,
  ): Promise<ConversationRecord | undefined> {
    this.assertOpen();
    const row = await this.prisma.durableConversation.findUnique({
      where: {id: BigInt(id)},
      select: {record: true},
    });
    return row ? decodeJson<ConversationRecord>(row.record) : undefined;
  }

  async scanConversations(
    query: ConversationQuery,
    limit: number,
    cursor: Cursor | undefined,
    _context: Context,
  ): Promise<Page<ConversationRecord, Cursor>> {
    this.assertOpen();
    const start = scanStart(query.order, cursor, 'ascending');
    const where: Prisma.DurableConversationWhereInput = {
      id:
        start.order === 'ascending'
          ? {gt: BigInt(start.after ?? -1)}
          : {
              lt:
                start.after !== undefined ? BigInt(start.after) : maxSafeBigInt,
            },
      ...(query.ownerConversationId !== undefined
        ? {ownerConversationId: BigInt(query.ownerConversationId)}
        : {}),
      ...(query.ownerTaskId !== undefined
        ? {ownerTaskId: BigInt(query.ownerTaskId)}
        : {}),
    };
    const rows = await this.prisma.durableConversation.findMany({
      where,
      orderBy: {id: start.order === 'ascending' ? 'asc' : 'desc'},
      take: limit + 1,
      select: {record: true},
    });
    return buildPage(
      rows.map((row) => decodeJson<ConversationRecord>(row.record)),
      limit,
      start.order,
    );
  }

  entry(id: EntryId, context: Context): Promise<StoredEntryResult | undefined>;
  entry(
    conversationId: ConversationId,
    id: EntryId,
    context: Context,
  ): Promise<StoredEntryResult | undefined>;
  entry(
    idOrConversationId: EntryId | ConversationId,
    idOrContext: EntryId | Context,
    context?: Context,
  ): Promise<StoredEntryResult | undefined> {
    return this.admitRead(() =>
      this.readEntry(idOrConversationId, idOrContext, context),
    );
  }

  findLatestHeadMarker(
    conversationId: ConversationId,
    atOrBeforeEntryId: EntryId | undefined,
    _context: Context,
  ): Promise<(EntryRecord & {readonly head: EntryId}) | undefined> {
    return this.admitRead(() =>
      this.readLatestHeadMarker(conversationId, atOrBeforeEntryId),
    );
  }

  scanEntries(
    query: EntryQuery,
    limit: number,
    cursor: Cursor | undefined,
    _context: Context,
  ): Promise<Page<EntryRecord, Cursor>> {
    return this.admitRead(() => this.readEntries(query, limit, cursor));
  }

  async task(id: TaskId, _context: Context): Promise<StoredTask | undefined> {
    this.assertOpen();
    const row = await this.prisma.durableTask.findUnique({
      where: {id: BigInt(id)},
      select: {record: true},
    });
    return row ? decodeJson<StoredTask>(row.record) : undefined;
  }

  async scanTasks(
    query: TaskQuery,
    limit: number,
    cursor: Cursor | undefined,
    _context: Context,
  ): Promise<Page<StoredTask, Cursor>> {
    this.assertOpen();
    const start = scanStart(query.order, cursor, 'ascending');
    const where: Prisma.DurableTaskWhereInput = {
      id:
        start.order === 'ascending'
          ? {gt: BigInt(start.after ?? -1)}
          : {
              lt:
                start.after !== undefined ? BigInt(start.after) : maxSafeBigInt,
            },
      ...(query.conversationId !== undefined
        ? {conversationId: BigInt(query.conversationId)}
        : {}),
      ...(query.kind !== undefined ? {kind: query.kind} : {}),
      ...(query.status !== undefined
        ? {status: query.status as DurableTaskStatus}
        : {}),
      ...(query.abortRequested !== undefined
        ? {abortRequested: query.abortRequested}
        : {}),
      ...(query.background !== undefined ? {background: query.background} : {}),
    };
    const rows = await this.prisma.durableTask.findMany({
      where,
      orderBy: {id: start.order === 'ascending' ? 'asc' : 'desc'},
      take: limit + 1,
      select: {record: true},
    });
    return buildPage(
      rows.map((row) => decodeJson<StoredTask>(row.record)),
      limit,
      start.order,
    );
  }

  async submission(
    id: SubmissionId,
    _context: Context,
  ): Promise<SubmissionRecord | undefined> {
    this.assertOpen();
    const row = await this.prisma.durableSubmission.findUnique({
      where: {id: BigInt(id)},
      select: {record: true},
    });
    return row ? decodeJson<SubmissionRecord>(row.record) : undefined;
  }

  async scanSubmissions(
    query: SubmissionQuery,
    limit: number,
    cursor: Cursor | undefined,
    _context: Context,
  ): Promise<Page<SubmissionRecord, Cursor>> {
    this.assertOpen();
    const start = scanStart(query.order, cursor, 'ascending');
    const where: Prisma.DurableSubmissionWhereInput = {
      id:
        start.order === 'ascending'
          ? {gt: BigInt(start.after ?? -1)}
          : {
              lt:
                start.after !== undefined ? BigInt(start.after) : maxSafeBigInt,
            },
      ...(query.conversationId !== undefined
        ? {conversationId: BigInt(query.conversationId)}
        : {}),
      ...(query.status !== undefined
        ? {status: query.status as DurableSubmissionStatus}
        : {}),
    };
    const rows = await this.prisma.durableSubmission.findMany({
      where,
      orderBy: {id: start.order === 'ascending' ? 'asc' : 'desc'},
      take: limit + 1,
      select: {record: true},
    });
    return buildPage(
      rows.map((row) => decodeJson<SubmissionRecord>(row.record)),
      limit,
      start.order,
    );
  }

  async submissionByRequest(
    conversationId: ConversationId,
    requestId: string,
    _context: Context,
  ): Promise<SubmissionRecord | undefined> {
    this.assertOpen();
    const row = await this.prisma.durableSubmission.findFirst({
      where: {
        conversationId: BigInt(conversationId),
        requestId,
      },
      select: {record: true},
    });
    return row ? decodeJson<SubmissionRecord>(row.record) : undefined;
  }

  async findDocument(
    address: DocumentAddress,
    at: DocumentPoint,
    _context: Context,
  ): Promise<DocumentRecord | undefined> {
    this.assertOpen();
    const parts = addressParts(address);
    const where: Prisma.DurableDocumentWhereInput = {
      kind: parts.kind,
      scopeKind: parts.scopeKind,
      ownerId: BigInt(parts.ownerId),
      family: parts.family,
      keyValue: parts.keyValue,
      ...(at === 'current'
        ? {retiredAt: null}
        : {
            createdAt: {lte: BigInt(at)},
            OR: [{retiredAt: null}, {retiredAt: {gt: BigInt(at)}}],
          }),
    };
    const row = await this.prisma.durableDocument.findFirst({
      where,
      orderBy: {createdAt: 'desc'},
      select: {record: true},
    });
    return row ? decodeJson<DocumentRecord>(row.record) : undefined;
  }

  async document(
    id: DocumentId,
    at: DocumentPoint,
    _context: Context,
  ): Promise<StoredDocument | undefined> {
    this.assertOpen();
    return this.prisma.$transaction((tx) =>
      this.materializeDocument(tx, id, at),
    );
  }

  async scanDocuments(
    query: DocumentQuery,
    limit: number,
    cursor: Cursor | undefined,
    _context: Context,
  ): Promise<Page<DocumentRecord, Cursor>> {
    this.assertOpen();
    const scope = scopeColumns(query.scope);
    const after = cursorId(cursor) ?? -1;
    const where: Prisma.DurableDocumentWhereInput = {
      scopeKind: scope.scopeKind,
      ownerId: BigInt(scope.ownerId),
      id: {gt: BigInt(after)},
      ...(query.kind !== undefined ? {kind: query.kind} : {}),
      ...(query.at === 'current'
        ? {retiredAt: null}
        : {
            createdAt: {lte: BigInt(query.at)},
            OR: [{retiredAt: null}, {retiredAt: {gt: BigInt(query.at)}}],
          }),
    };
    const rows = await this.prisma.durableDocument.findMany({
      where,
      orderBy: {id: 'asc'},
      take: limit + 1,
      select: {record: true},
    });
    return buildPage(
      rows.map((row) => decodeJson<DocumentRecord>(row.record)),
      limit,
    );
  }

  close(_context: Context): Promise<void> {
    if (this.closing === undefined) {
      this.closed = true;
      this.closing = this.closeInternal();
    }
    return this.closing;
  }

  private async closeInternal(): Promise<void> {
    if (this.admittedReads > 0) {
      await new Promise<void>((resolve) => {
        this.readsDrained = resolve;
      });
    }
    if (this.disconnectOnClose) {
      await this.prisma.$disconnect();
    }
  }

  private async admitRead<T>(read: () => Promise<T>): Promise<T> {
    this.assertOpen();
    this.admittedReads++;
    try {
      return await read();
    } finally {
      if (--this.admittedReads === 0) {
        this.readsDrained?.();
      }
    }
  }

  private async readConversation(
    id: ConversationId,
  ): Promise<ConversationRecord | undefined> {
    const row = await this.prisma.durableConversation.findUnique({
      where: {id: BigInt(id)},
      select: {record: true},
    });
    return row ? decodeJson<ConversationRecord>(row.record) : undefined;
  }

  private async readEntry(
    idOrConversationId: EntryId | ConversationId,
    idOrContext: EntryId | Context,
    context?: Context,
  ): Promise<StoredEntryResult | undefined> {
    const id =
      context === undefined
        ? asId<EntryId>(idOrConversationId)
        : typeof idOrContext === 'number'
          ? asId<EntryId>(idOrContext)
          : undefined;
    if (id === undefined) {
      throw new StorageRequestError('Storage.entry() requires an entry ID');
    }

    let conversation: ConversationRecord | undefined;
    if (context !== undefined) {
      const conversationId = asId<ConversationId>(idOrConversationId);
      conversation = await this.readConversation(conversationId);
      if (conversation === undefined) {
        throw new StorageRequestError(
          `Unknown conversation: ${conversationId}`,
        );
      }
    }

    const row = await this.prisma.durableEntry.findUnique({
      where: {id: BigInt(id)},
      select: {record: true, commitSeq: true},
    });
    if (row === undefined || row === null) {
      return undefined;
    }

    const entry = decodeJson<EntryRecord>(row.record);
    if (conversation !== undefined) {
      let upperEntryId = Number.POSITIVE_INFINITY;
      while (conversation.id !== entry.conversationId) {
        if (conversation.parent === undefined) {
          return undefined;
        }
        upperEntryId = Math.min(upperEntryId, conversation.parent.at);
        const parent = await this.readConversation(
          conversation.parent.conversationId,
        );
        if (parent === undefined) {
          return undefined;
        }
        conversation = parent;
      }
      if (entry.id > upperEntryId) {
        return undefined;
      }
    }
    return {entry, commitSeq: asSeq(Number(row.commitSeq))};
  }

  private async readLatestHeadMarker(
    conversationId: ConversationId,
    atOrBeforeEntryId: EntryId | undefined,
  ): Promise<(EntryRecord & {readonly head: EntryId}) | undefined> {
    let conversation = await this.readConversation(conversationId);
    if (conversation === undefined) {
      throw new StorageRequestError(`Unknown conversation: ${conversationId}`);
    }
    let upper = atOrBeforeEntryId;
    while (true) {
      const row = await this.prisma.durableEntry.findFirst({
        where: {
          conversationId: BigInt(conversation.id),
          head: {not: null},
          ...(upper !== undefined ? {id: {lte: BigInt(upper)}} : {}),
        },
        orderBy: {id: 'desc'},
        select: {record: true},
      });
      if (row !== null) {
        return decodeJson<EntryRecord & {readonly head: EntryId}>(row.record);
      }
      if (conversation.parent === undefined) {
        return undefined;
      }
      upper =
        upper === undefined
          ? conversation.parent.at
          : asId<EntryId>(Math.min(upper, conversation.parent.at));
      const parent = await this.readConversation(
        conversation.parent.conversationId,
      );
      if (parent === undefined) {
        return undefined;
      }
      conversation = parent;
    }
  }

  private async readEntries(
    query: EntryQuery,
    limit: number,
    cursor: Cursor | undefined,
  ): Promise<Page<EntryRecord, Cursor>> {
    const {order, after} = scanStart(query.order, cursor, 'descending');
    if (order === 'ascending') {
      return this.readEntriesAscending(query, limit, after);
    }

    let conversation = await this.readConversation(query.conversationId);
    if (conversation === undefined) {
      throw new StorageRequestError(
        `Unknown conversation: ${query.conversationId}`,
      );
    }
    let upper: number | undefined = query.maxEntryId;
    if (after !== undefined) {
      upper = Math.min(upper ?? Number.MAX_SAFE_INTEGER, after - 1);
    }

    const values: EntryRecord[] = [];
    while (true) {
      const idFilter: Prisma.BigIntFilter = {};
      if (query.minEntryId !== undefined) {
        idFilter.gte = BigInt(query.minEntryId);
      }
      if (upper !== undefined) {
        idFilter.lte = BigInt(upper);
      }
      const rows = await this.prisma.durableEntry.findMany({
        where: {
          conversationId: BigInt(conversation.id),
          ...(Object.keys(idFilter).length > 0 ? {id: idFilter} : {}),
        },
        orderBy: {id: 'desc'},
        take: limit + 1 - values.length,
        select: {record: true},
      });
      for (const row of rows) {
        values.push(decodeJson<EntryRecord>(row.record));
      }
      if (values.length > limit || conversation.parent === undefined) {
        break;
      }
      upper =
        upper === undefined
          ? conversation.parent.at
          : Math.min(upper, conversation.parent.at);
      if (query.minEntryId !== undefined && upper < query.minEntryId) {
        break;
      }
      const parent = await this.readConversation(
        conversation.parent.conversationId,
      );
      if (parent === undefined) {
        break;
      }
      conversation = parent;
    }
    return buildPage(values, limit, 'descending');
  }

  private async readEntriesAscending(
    query: EntryQuery,
    limit: number,
    after: number | undefined,
  ): Promise<Page<EntryRecord, Cursor>> {
    const segments: Array<{
      conversationId: ConversationId;
      upper: number | undefined;
    }> = [];
    let conversation = await this.readConversation(query.conversationId);
    if (conversation === undefined) {
      throw new StorageRequestError(
        `Unknown conversation: ${query.conversationId}`,
      );
    }
    let upper: number | undefined = query.maxEntryId;
    while (true) {
      segments.push({conversationId: conversation.id, upper});
      if (conversation.parent === undefined) {
        break;
      }
      upper =
        upper === undefined
          ? conversation.parent.at
          : Math.min(upper, conversation.parent.at);
      if (query.minEntryId !== undefined && upper < query.minEntryId) {
        break;
      }
      const parent = await this.readConversation(
        conversation.parent.conversationId,
      );
      if (parent === undefined) {
        break;
      }
      conversation = parent;
    }

    let lower: number | undefined = query.minEntryId;
    if (after !== undefined) {
      lower = Math.max(lower ?? after + 1, after + 1);
    }

    const values: EntryRecord[] = [];
    for (const segment of segments.reverse()) {
      const idFilter: Prisma.BigIntFilter = {};
      if (lower !== undefined) {
        idFilter.gte = BigInt(lower);
      }
      if (segment.upper !== undefined) {
        idFilter.lte = BigInt(segment.upper);
      }
      const rows = await this.prisma.durableEntry.findMany({
        where: {
          conversationId: BigInt(segment.conversationId),
          ...(Object.keys(idFilter).length > 0 ? {id: idFilter} : {}),
        },
        orderBy: {id: 'asc'},
        take: limit + 1 - values.length,
        select: {record: true},
      });
      for (const row of rows) {
        values.push(decodeJson<EntryRecord>(row.record));
      }
      if (values.length > limit) {
        break;
      }
    }
    return buildPage(values, limit, 'ascending');
  }

  private async checkBatch(
    tx: PrismaTx,
    state: CommitState,
    pending: PendingWrites,
    writes: readonly StorageWrite[],
  ): Promise<
    | {kind: 'checked'; actions: Map<DocumentId, DocumentAction>}
    | {kind: 'refused'; refused: unknown}
  > {
    let actions: Map<DocumentId, DocumentAction>;
    try {
      actions = prepareDocumentActions(writes);
      state.check(writes, actions);
    } catch (error) {
      return {kind: 'refused', refused: error};
    }

    const hasCopy = [...actions.values()].some(
      (action) => action.copy !== undefined,
    );
    if (!hasCopy) {
      return {kind: 'checked', actions};
    }

    await pending.flush(tx);
    try {
      await this.resolveCopies(tx, actions);
    } catch (error) {
      if (error instanceof Prisma.PrismaClientKnownRequestError) {
        throw error;
      }
      return {kind: 'refused', refused: error};
    }
    return {kind: 'checked', actions};
  }

  private async resolveCopies(
    tx: PrismaTx,
    actions: ReadonlyMap<DocumentId, DocumentAction>,
  ): Promise<void> {
    for (const [id, action] of actions) {
      if (action.copy === undefined || action.create === undefined) {
        continue;
      }
      try {
        const stored = await this.materializeDocument(
          tx,
          action.copy.id,
          action.copy.at,
        );
        if (stored === undefined) {
          throw new Error(
            `Fork source document ${action.copy.id} cannot be read`,
          );
        }
        const create = action.create;
        if (
          stored.record.scope.kind !== 'conversation' ||
          create.scope.kind !== 'conversation' ||
          stored.record.kind !== create.kind ||
          stored.record.key !== create.key ||
          stored.record.history !== create.history ||
          stored.record.fork !== create.fork
        ) {
          throw new Error(
            `Fork source document ${action.copy.id} does not match the copied record`,
          );
        }
        action.content = {
          kind: 'base',
          version: stored.version,
          value: stored.value,
        };
      } catch (error) {
        if (error instanceof Prisma.PrismaClientKnownRequestError) {
          throw error;
        }
        throw new Error(`Document copy ${id} was rejected`, {cause: error});
      }
    }
  }

  private async materializeDocument(
    tx: PrismaTx,
    id: DocumentId,
    at: DocumentPoint,
  ): Promise<StoredDocument | undefined> {
    const row = await tx.durableDocument.findUnique({
      where: {id: BigInt(id)},
      select: {record: true},
    });
    if (row === null) {
      return undefined;
    }
    const record = decodeJson<DocumentRecord>(row.record);
    if (at !== 'current' && isCurrentOnly(record)) {
      throw new StorageRequestError(
        `Document ${id} does not retain historical content`,
      );
    }
    if (!isAliveAt(record, at)) {
      return undefined;
    }
    const upper = at === 'current' ? maxSafeBigInt : BigInt(at);
    const base = await tx.durableDocumentRevision.findFirst({
      where: {
        documentId: BigInt(id),
        kind: 'base',
        seq: {lte: upper},
      },
      orderBy: {seq: 'desc'},
      select: {seq: true, version: true, content: true},
    });
    if (base === null) {
      throw new Error(`Document ${id} is missing a required base`);
    }
    let value = decodeJson<JsonObject>(base.content);
    const tail = await tx.durableDocumentRevision.findMany({
      where: {
        documentId: BigInt(id),
        seq: {gt: base.seq, lte: upper},
      },
      orderBy: {seq: 'asc'},
      select: {kind: true, version: true, content: true},
    });
    for (const revision of tail) {
      if (revision.kind !== 'delta' || revision.version !== base.version) {
        throw new Error(
          `Document ${id} crosses a stored version boundary without a base`,
        );
      }
      value = apply(value, decodeJson<Op[]>(revision.content)) as JsonObject;
    }
    return {
      record,
      version: base.version,
      value,
      deltasSinceBase: tail.length,
    };
  }

  private candidateNextId(writes: readonly StorageWrite[]): number {
    let nextId = this.nextId;
    for (const write of writes) {
      const id = claimOf(write)?.id;
      if (id !== undefined) {
        nextId = Math.max(nextId, id + 1);
      }
    }
    return nextId;
  }

  private assertOpen(): void {
    if (this.closed) {
      throw new Error('PrismaDurableStorage is closed');
    }
  }
}
