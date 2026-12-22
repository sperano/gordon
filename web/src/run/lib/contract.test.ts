// contract.ts against the schema of lucarne.transcript/v1, the reference
// the Go package's own drift tests hold the Go types to: the same object
// fields, optional exactly where the schema does not require them, the
// same object types where the schema refers to a definition, the same
// enums in the same order, and the same payload field for each event kind.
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

/** The definition name a schema refers to, when that definition is an object or an enum. */
function namedRef(schema: Schema): string | undefined {
  const name = schema.$ref?.replace('#/$defs/', '');
  return name && (defs[name].type === 'object' || defs[name].enum) ? name : undefined;
}

/** The TypeScript type a schema property must have, when the schema names one. */
function expectedType(schema: Schema): string | undefined {
  const ref = namedRef(schema);
  if (ref) {
    return ref === 'Event' ? 'TranscriptEvent' : ref;
  }
  const item = schema.items && namedRef(schema.items);
  if (item) {
    return `${item === 'Event' ? 'TranscriptEvent' : item}[]`;
  }
  return undefined;
}

/** Fails with the first difference between a schema object and TypeScript fields. */
function checkObject(where: string, schema: Schema, fields: Map<string, Field>) {
  const props = schema.properties ?? {};
  expect([...fields.keys()].sort(), `${where}: fields`).toEqual(Object.keys(props).sort());
  for (const [name, prop] of Object.entries(props)) {
    const field = fields.get(name)!;
    expect(field.optional, `${where}.${name}: optional`).toBe(!(schema.required ?? []).includes(name));
    const type = expectedType(prop);
    if (type) {
      expect(field.type, `${where}.${name}: type`).toBe(type);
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
