// contract.ts against the schema of lucarne.transcript/v1, the reference
// the Go package's own drift tests hold the Go types to: the same object
// fields, optional exactly where the schema does not require them, each
// of the type the schema gives it (a named definition, a scalar's
// primitive, an enum's alias), the same enums in the same order, and the
// same payload field for each event kind.
import { readFileSync } from 'node:fs';
import ts from 'typescript';
import { describe, expect, it } from 'vitest';
import * as contract from './contract';

// Vitest runs from web/ (jsdom's import.meta.url is no file: URL).
const SCHEMA_PATH = '../internal/podlog/contract/v1/transcript.schema.json';
const CONTRACT_PATH = 'src/run/lib/contract.ts';

interface Schema {
  type?: string;
  $ref?: string;
  enum?: string[];
  const?: string;
  properties?: Record<string, Schema>;
  required?: string[];
  items?: Schema;
  oneOf?: Schema[];
}

interface Field {
  optional: boolean;
  /** The type as written, without readonly. */
  type: string;
  /** The members of an inline object type. */
  members?: Map<string, Field>;
}

const defs: Record<string, Schema> = JSON.parse(readFileSync(SCHEMA_PATH, 'utf8')).$defs;

const source = ts.createSourceFile(CONTRACT_PATH, readFileSync(CONTRACT_PATH, 'utf8'), ts.ScriptTarget.Latest, true);

function fieldsOf(members: ts.NodeArray<ts.TypeElement>): Map<string, Field> {
  const fields = new Map<string, Field>();
  for (const m of members) {
    if (!ts.isPropertySignature(m) || !m.type) {
      throw new Error(`${CONTRACT_PATH}: unexpected member ${m.getText(source)}`);
    }
    const type = m.type.getText(source).replace(/\breadonly\s+/g, '');
    const members = ts.isTypeLiteralNode(m.type) ? fieldsOf(m.type.members) : undefined;
    fields.set(m.name.getText(source), { optional: m.questionToken !== undefined, type, members });
  }
  return fields;
}

/** Every exported interface of contract.ts, by name. */
const interfaces = new Map<string, Map<string, Field>>();
source.forEachChild((node) => {
  if (ts.isInterfaceDeclaration(node)) {
    interfaces.set(node.name.text, fieldsOf(node.members));
  }
});

/** The interfaces contract.ts adds of its own, with no schema definition. */
const TS_ONLY = ['EventBase', 'EventPayloads', 'Documents'];

/** The schema objects, without Event: its payloads are EventPayloads'. */
const objects = Object.keys(defs).filter((name) => defs[name].type === 'object' && name !== 'Event');

/** Every type alias of contract.ts, by name, with its type as written. */
const aliases = new Map<string, string>();
source.forEachChild((node) => {
  if (ts.isTypeAliasDeclaration(node)) {
    aliases.set(node.name.text, node.type.getText(source));
  }
});

/** The TypeScript type of each JSON Schema primitive. */
const PRIMITIVES: Record<string, string> = { string: 'string', integer: 'number', number: 'number', boolean: 'boolean' };

/** The TypeScript type of each schema constant definition. */
const CONSTANTS: Record<string, string> = { SchemaVersion: 'typeof SCHEMA_VERSION' };

/** The alias contract.ts gives a schema enum: `(typeof CONSTANT)[number]`. */
const ENUM_ALIAS = /^\(typeof (\w+)\)\[number\]$/;

function primitive(where: string, type: string | undefined): string {
  const mapped = type && PRIMITIVES[type];
  if (!mapped) {
    throw new Error(`${where}: no TypeScript type for schema type ${type}`);
  }
  return mapped;
}

/**
 * The TypeScript type a schema property must have, or undefined for an
 * inline object (its members are compared) or an inline enum (its alias
 * is). A definition that is an object or an enum, or that contract.ts
 * aliases, is named; any other scalar definition is its primitive.
 */
function expectedType(where: string, schema: Schema): string | undefined {
  const name = schema.$ref?.replace('#/$defs/', '');
  if (name) {
    const def = defs[name];
    if (name === 'Event') return 'TranscriptEvent';
    if (CONSTANTS[name]) return CONSTANTS[name];
    if (def.type === 'object' || def.enum || aliases.has(name)) return name;
    return primitive(`${where} ($defs/${name})`, def.type);
  }
  if (schema.type === 'array') {
    const item = expectedType(`${where}[]`, schema.items ?? {});
    return item && `${item}[]`;
  }
  if (schema.enum || schema.type === 'object') return undefined;
  if (schema.type === undefined) return 'unknown';
  return primitive(where, schema.type);
}

/** Fails unless type is an alias of contract.ts over a constant listing values. */
function checkEnumAlias(where: string, type: string, values: string[]) {
  const constant = aliases.get(type)?.match(ENUM_ALIAS)?.[1];
  expect(constant, `${where}: ${type} is an enum alias`).toBeDefined();
  expect((contract as Record<string, unknown>)[constant!], `${where}: ${constant}`).toEqual(values);
}

/** Fails with the first difference between a schema object and TypeScript fields. */
function checkObject(where: string, schema: Schema, fields: Map<string, Field>) {
  const props = schema.properties ?? {};
  expect([...fields.keys()].sort(), `${where}: fields`).toEqual(Object.keys(props).sort());
  for (const [name, prop] of Object.entries(props)) {
    const field = fields.get(name)!;
    expect(field.optional, `${where}.${name}: optional`).toBe(!(schema.required ?? []).includes(name));
    const type = expectedType(`${where}.${name}`, prop);
    if (type) {
      expect(field.type, `${where}.${name}: type`).toBe(type);
    }
    if (prop.enum) {
      checkEnumAlias(`${where}.${name}`, field.type, prop.enum);
    }
    if (prop.type === 'object' && prop.properties) {
      expect(field.members, `${where}.${name}: an inline object`).toBeDefined();
      checkObject(`${where}.${name}`, prop, field.members!);
    }
  }
}

function property(def: string, ...path: string[]): Schema {
  let schema = defs[def];
  for (const name of path) {
    schema = schema.properties![name];
  }
  return schema;
}

/** Each schema enum with the constant of contract.ts that mirrors it. */
const ENUMS: [string, Schema, readonly string[]][] = [
  ['run phases', property('Run', 'phase'), contract.RUN_PHASES],
  ['runner kinds', defs.RunnerKind, contract.RUNNER_KINDS],
  ['container states', property('ContainerState', 'state'), contract.CONTAINER_STATES],
  ['coverage states', property('Coverage', 'state'), contract.COVERAGE_STATES],
  ['event kinds', property('Event', 'kind'), contract.EVENT_KINDS],
  ['message roles', property('Message', 'role'), contract.MESSAGE_ROLES],
  ['message types', property('Message', 'type'), contract.MESSAGE_TYPES],
  ['tool result statuses', property('ToolResult', 'status'), contract.TOOL_RESULT_STATUSES],
  ['tool progress phases', property('ToolProgress', 'phase'), contract.TOOL_PROGRESS_PHASES],
  ['media kinds', property('Media', 'type'), contract.MEDIA_KINDS],
  ['edit changes', property('Edit', 'change'), contract.EDIT_CHANGES],
  ['usage scopes', property('Usage', 'scope'), contract.USAGE_SCOPES],
  ['lifecycle phases', property('Lifecycle', 'phase'), contract.LIFECYCLE_PHASES],
  ['raw reasons', property('Raw', 'reason'), contract.RAW_REASONS],
  ['gap reasons', property('Gap', 'reason'), contract.GAP_REASONS],
  ['reset reasons', property('Reset', 'reason'), contract.RESET_REASONS],
  ['end reasons', property('End', 'reason'), contract.END_REASONS],
  ['error codes', property('ErrorResponse', 'error', 'code'), contract.ERROR_CODES],
  ['cost statuses', defs.CostStatus, contract.COST_STATUSES],
];

describe('contract.ts against transcript.schema.json', () => {
  it('names the schema version', () => {
    expect(contract.SCHEMA_VERSION).toBe(defs.SchemaVersion.const);
  });

  it('has an interface for each schema object, and no other but its own helpers', () => {
    expect([...interfaces.keys()].filter((n) => !TS_ONLY.includes(n)).sort()).toEqual([...objects].sort());
  });

  it.each(objects)('%s has the schema object\'s fields, each optional exactly when not required', (name) => {
    checkObject(name, defs[name], interfaces.get(name)!);
  });

  it('gives an event the schema\'s common fields', () => {
    checkObject('Event', { ...defs.Event, oneOf: undefined }, interfaces.get('EventBase')!);
  });

  it('gives each event kind the schema\'s payload field and type, required', () => {
    const payloads = interfaces.get('EventPayloads')!;
    const branches = defs.Event.oneOf!.map((branch) => {
      const props = { ...branch.properties };
      const kind = props.kind.const!;
      delete props.kind;
      return [kind, { properties: props, required: branch.required, type: 'object' }] as const;
    });
    expect([...payloads.keys()]).toEqual(branches.map(([kind]) => kind));
    for (const [kind, schema] of branches) {
      expect(payloads.get(kind)!.optional, `${kind}: optional`).toBe(false);
      checkObject(`EventPayloads.${kind}`, schema, payloads.get(kind)!.members!);
    }
  });

  it.each([
    ['AttemptUpdate', 'seq', 'string', 'number'],
    ['Run', 'created', 'number', 'Time'],
    ['Run', 'deleted', 'string', 'boolean'],
  ])('fails when %s.%s is written as %s', (def, name, swapped, want) => {
    const fields = new Map(interfaces.get(def)!);
    expect(fields.get(name)!.type).toBe(want);
    fields.set(name, { ...fields.get(name)!, type: swapped });
    expect(() => checkObject(def, defs[def], fields)).toThrow(`${def}.${name}: type`);
  });

  it.each([
    ['LifecyclePhase', 'Run.phase: LIFECYCLE_PHASES'],
    ['string', 'Run.phase: string is an enum alias'],
  ])('fails when the enum Run.phase is written as %s', (swapped, message) => {
    const fields = new Map(interfaces.get('Run')!);
    expect(fields.get('phase')!.type).toBe('RunPhase');
    fields.set('phase', { ...fields.get('phase')!, type: swapped });
    expect(() => checkObject('Run', defs.Run, fields)).toThrow(message);
  });

  it.each(ENUMS)('lists the %s in the schema\'s order', (_name, schema, values) => {
    expect(values).toEqual(schema.enum);
  });

  it('lists as documents only schema definitions, each of its own type', () => {
    for (const [name, field] of interfaces.get('Documents')!) {
      expect(defs[name], `$defs/${name}`).toBeDefined();
      expect(field.type).toBe(name === 'Event' ? 'TranscriptEvent' : name);
    }
  });
});
