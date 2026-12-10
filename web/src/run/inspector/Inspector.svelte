<script lang="ts">
  // Lucarne's inspector over the events Gordon stored for one attempt: the
  // run's context, the events one row each (search, filters, keys), and the
  // selected event's detail (facts, related events, the normalized JSON).
  import Completeness from '../conversation/Completeness.svelte';
  import type { Attempt } from '../lib/contract';
  import {
    filterEvents,
    filtering,
    kindCounts,
    NO_FILTER,
    searchEvents,
    stepMatch,
    toolNames,
    type EventFilter,
  } from '../lib/filters';
  import { LIMITS } from '../lib/limits';
  import type { StoredRunView } from '../lib/stored';
  import EventDetail from './EventDetail.svelte';
  import EventFilters from './EventFilters.svelte';
  import EventList from './EventList.svelte';
  import RunContext from './RunContext.svelte';

  let {
    view,
    attempt,
  }: {
    view: StoredRunView;
    /** The attempt shown, chosen above the views. */
    attempt: Attempt;
  } = $props();

  let query = $state('');
  let filter: EventFilter = $state.raw(NO_FILTER);
  let event: string | undefined = $state();
  // Once the reader changed a filter, the list it rebuilds leaves the focus where the reader is.
  let refiltered = $state(false);

  const dropped = $derived(view.header.dropped + view.header.sourceDropped);
  const conversation = $derived(view.conversationOf(attempt.id));
  const shownEvent = $derived(
    event !== undefined && conversation.itemOf.has(event)
      ? conversation.events.find((e) => e.id === event)
      : undefined,
  );
  const listed = $derived(filterEvents(conversation, filter));
  const matches = $derived(searchEvents(listed, query));
  const matchOrder = $derived(listed.filter((e) => matches.has(e.id)).map((e) => e.id));
  const listedIndex = $derived.by(() => {
    if (shownEvent === undefined) return undefined;
    const i = listed.indexOf(shownEvent);
    return i === -1 ? undefined : i;
  });
  const current = $derived.by(() => {
    if (shownEvent === undefined) return undefined;
    const i = matchOrder.indexOf(shownEvent.id);
    return i === -1 ? undefined : i;
  });
  const hidden = $derived(shownEvent !== undefined && listedIndex === undefined);
  let detail: HTMLElement | undefined = $state();
  let list: HTMLElement | undefined = $state();

  function select(id: string): void {
    event = id;
  }

  function changeFilter(next: EventFilter): void {
    filter = next;
    refiltered = true;
  }

  function resetFilters(): void {
    query = '';
    changeFilter(NO_FILTER);
  }

  function step(direction: 1 | -1): void {
    const i = stepMatch(listed, matches, listedIndex, direction);
    const next = i === undefined ? undefined : listed[i];
    if (next) select(next.id);
  }

  // Escape in the detail goes back to the list, where the keys move the selection.
  function onkeydown(e: KeyboardEvent): void {
    if (e.key !== 'Escape') return;
    e.preventDefault();
    list?.querySelector<HTMLElement>('[role=listbox]')?.focus();
  }
</script>

<div class="inspector">
  <details class="context" open>
    <summary>Run context</summary>
    <RunContext
      run={view.header.run}
      runName={view.header.runName}
      selected={attempt}
      {dropped}
      events={conversation.events}
    />
    <Completeness {attempt} />
  </details>
  <div class="panes">
    <section class="pane events" aria-label="Events" bind:this={list}>
      <EventFilters
        bind:query
        {filter}
        kinds={kindCounts(conversation.events)}
        tools={toolNames(conversation)}
        listed={listed.length}
        total={conversation.events.length}
        matches={matches.size}
        {current}
        onfilter={changeFilter}
        onstep={step}
        onreset={resetFilters}
      />
      {#if hidden}
        <p class="notice info" role="note">
          The selected event is not among the events the filters list.
          <button
            type="button"
            onclick={() => {
              changeFilter(NO_FILTER);
            }}>List every event</button
          >
        </p>
      {/if}
      {#if filtering(filter) && listed.length === 0}
        <p class="muted">No event of this attempt passes the filters.</p>
      {:else}
        {#key `${attempt.id} ${JSON.stringify(filter)}`}
          <EventList
            {conversation}
            events={listed}
            {matches}
            coverage={attempt.coverage.state}
            selected={shownEvent?.id}
            focusOnMount={!refiltered}
            onselect={select}
            onopen={() => detail?.focus()}
          />
        {/key}
      {/if}
    </section>
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <section class="pane detail" aria-label="Event detail" tabindex="-1" bind:this={detail} {onkeydown}>
      {#if shownEvent}
        <EventDetail
          {conversation}
          event={shownEvent}
          {attempt}
          {dropped}
          limits={LIMITS}
          onselect={select}
        />
      {:else}
        <p class="muted">
          Select an event in the list: ↑ and ↓ move, Page Up and Page Down by a page, Home and End to
          the ends, Enter comes here and Escape goes back.
        </p>
      {/if}
    </section>
  </div>
</div>

<style>
  .inspector {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  .context summary {
    cursor: pointer;
    font-size: var(--font-size-sm);
    font-weight: 600;
  }
  .context[open] summary {
    margin-bottom: 0.5rem;
  }
  .panes {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    gap: 1rem;
    align-items: start;
  }
  @media (max-width: 60rem) {
    .panes {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .events {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    min-width: 0;
  }
  /* Each pane scrolls in its own box, as the conversation does: following a live run must not scroll the page. */
  .pane {
    max-height: var(--run-output-height);
    overflow: auto;
    padding: 0.25rem 0.25rem 1rem;
    box-sizing: border-box;
  }
  .detail:focus-visible {
    outline: 2px solid var(--color-focus);
    outline-offset: 2px;
  }
</style>
