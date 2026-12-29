import { HttpErrorResponse } from '@angular/common/http';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { CurrencyPipe, DatePipe, DecimalPipe } from '@angular/common';
import { Subscription, forkJoin } from 'rxjs';

import { EventItem, Summary, TOOLS } from './models';
import { UsageApi } from './usage-api.service';

/** idle: nada consultado · loading · ready: há dados · empty: pessoa sem dados · error */
type ViewState = 'idle' | 'loading' | 'ready' | 'empty' | 'error';

const MONTH_PATTERN = /^\d{4}-(0[1-9]|1[0-2])$/;

@Component({
  selector: 'app-root',
  imports: [CurrencyPipe, DatePipe, DecimalPipe],
  templateUrl: './app.html',
  styleUrl: './app.css',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class App {
  private readonly api = inject(UsageApi);
  private subscription?: Subscription;

  // Campos do formulário.
  protected readonly developerId = signal('');
  protected readonly month = signal(new Date().toISOString().slice(0, 7)); // mês corrente (UTC, como a API)
  protected readonly formError = signal('');

  // Resultado da consulta.
  protected readonly state = signal<ViewState>('idle');
  protected readonly errorMessage = signal('');
  protected readonly summary = signal<Summary | null>(null);
  protected readonly events = signal<EventItem[]>([]);
  protected readonly nextToken = signal<string | null>(null);
  protected readonly loadingMore = signal(false);
  protected readonly loadMoreError = signal('');

  /** Pessoa efetivamente consultada (o campo de texto pode mudar depois). */
  private activeDeveloper = '';

  /** Linhas da tabela por ferramenta, sempre na mesma ordem. */
  protected readonly toolRows = computed(() => {
    const s = this.summary();
    return TOOLS.map((t) => ({ ...t, ...(s?.by_tool[t.id] ?? { quantity: 0, cost_usd: 0, events: 0 }) }));
  });

  protected unitOf(tool: string): string {
    return TOOLS.find((t) => t.id === tool)?.unit ?? '';
  }

  protected onDeveloperInput(event: Event): void {
    this.developerId.set((event.target as HTMLInputElement).value);
  }

  protected onMonthInput(event: Event): void {
    this.month.set((event.target as HTMLInputElement).value);
  }

  /** Consulta resumo e eventos recentes em paralelo. */
  protected search(event: Event): void {
    event.preventDefault();
    const developer = this.developerId().trim();
    if (!developer) {
      this.formError.set('Informe o developer_id.');
      return;
    }
    if (!MONTH_PATTERN.test(this.month())) {
      this.formError.set('Informe o mês no formato AAAA-MM (ex.: 2026-12).');
      return;
    }
    this.formError.set('');

    this.subscription?.unsubscribe(); // descarta uma consulta anterior ainda em andamento
    this.state.set('loading');
    this.loadMoreError.set('');
    this.activeDeveloper = developer;

    this.subscription = forkJoin({
      summary: this.api.summary(developer, this.month()),
      events: this.api.events(developer),
    }).subscribe({
      next: ({ summary, events }) => {
        this.summary.set(summary);
        this.events.set(events.items);
        this.nextToken.set(events.next_token ?? null);
        this.state.set('ready');
      },
      error: (err: unknown) => {
        if (err instanceof HttpErrorResponse && err.status === 404) {
          this.summary.set(null);
          this.events.set([]);
          this.nextToken.set(null);
          this.state.set('empty');
          return;
        }
        this.errorMessage.set(describeError(err));
        this.state.set('error');
      },
    });
  }

  /** Busca a próxima página da lista de eventos (paginação por next_token). */
  protected loadMore(): void {
    const token = this.nextToken();
    if (!token || this.loadingMore()) {
      return;
    }
    this.loadingMore.set(true);
    this.loadMoreError.set('');
    this.api.events(this.activeDeveloper, 20, token).subscribe({
      next: (page) => {
        this.events.update((current) => [...current, ...page.items]);
        this.nextToken.set(page.next_token ?? null);
        this.loadingMore.set(false);
      },
      error: (err: unknown) => {
        this.loadMoreError.set(describeError(err));
        this.loadingMore.set(false);
      },
    });
  }
}

/** Traduz erros HTTP em mensagens para a pessoa usuária. */
function describeError(err: unknown): string {
  if (!(err instanceof HttpErrorResponse)) {
    return 'Erro inesperado.';
  }
  if (err.status === 0) {
    return 'Não foi possível conectar à API. Verifique se ela está no ar.';
  }
  if (err.status === 400 && Array.isArray(err.error?.errors)) {
    return (err.error.errors as { field: string; message: string }[])
      .map((e) => `${e.field}: ${e.message}`)
      .join(' · ');
  }
  if (err.status >= 500) {
    return 'A API encontrou um erro. Tente novamente em instantes.';
  }
  return `Falha na consulta (HTTP ${err.status}).`;
}
