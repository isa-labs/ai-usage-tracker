import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { ComponentFixture, TestBed } from '@angular/core/testing';

import { App } from './app';
import { EventPage, Summary } from './models';

const summary: Summary = {
  developer_id: 'dev-ana',
  month: '2026-12',
  total_cost_usd: 147.46,
  total_events: 6,
  by_tool: {
    devin: { quantity: 16.5, cost_usd: 37.13, events: 2 },
    copilot: { quantity: 370, cost_usd: 14.8, events: 2 },
    bedrock: { quantity: 250000, cost_usd: 95.53, events: 2 },
  },
  last_activity: '2026-12-18T08:55:00Z',
};

const page = (n: number, next?: string): EventPage => ({
  items: Array.from({ length: n }, (_, i) => ({
    event_id: `id-${next ?? 'first'}-${i}`,
    tool: 'devin' as const,
    quantity: 1,
    cost_usd: 2,
    timestamp: '2026-12-18T08:55:00Z',
  })),
  next_token: next,
});

describe('App', () => {
  let fixture: ComponentFixture<App>;
  let http: HttpTestingController;
  let el: HTMLElement;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [App],
      providers: [provideHttpClient(), provideHttpClientTesting()],
    }).compileComponents();
    fixture = TestBed.createComponent(App);
    http = TestBed.inject(HttpTestingController);
    el = fixture.nativeElement as HTMLElement;
    await fixture.whenStable();
  });

  afterEach(() => http.verify());

  async function search(developerId: string, month = '2026-12'): Promise<void> {
    const dev = el.querySelector<HTMLInputElement>('input[name=developer_id]')!;
    dev.value = developerId;
    dev.dispatchEvent(new Event('input'));
    const m = el.querySelector<HTMLInputElement>('input[name=month]')!;
    m.value = month;
    m.dispatchEvent(new Event('input'));
    el.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
    await fixture.whenStable();
  }

  const flush = async (summaryBody: Summary, eventsBody: EventPage) => {
    http.expectOne((r) => r.url.endsWith('/summary')).flush(summaryBody);
    http.expectOne((r) => r.url.endsWith('/events')).flush(eventsBody);
    await fixture.whenStable();
  };

  it('começa com uma instrução, sem chamar a API', () => {
    expect(el.textContent).toContain('Informe um developer_id');
    http.expectNone(() => true);
  });

  it('valida o formulário antes de chamar a API', async () => {
    await search('   ');
    expect(el.textContent).toContain('Informe o developer_id');
    await search('dev-ana', 'dezembro');
    expect(el.textContent).toContain('AAAA-MM');
    http.expectNone(() => true);
  });

  it('mostra carregando e depois resumo, tabela por ferramenta e eventos', async () => {
    await search('dev-ana');
    expect(el.textContent).toContain('Carregando');

    await flush(summary, page(3));
    expect(el.textContent).toContain('Resumo de 2026-12');
    expect(el.textContent).toContain('$147.46');
    expect(el.querySelectorAll('tbody tr').length).toBe(3);
    expect(el.querySelectorAll('.events li').length).toBe(3);
  });

  it('estado vazio quando a API responde 404', async () => {
    await search('ninguem');
    http.expectOne((r) => r.url.endsWith('/summary')).flush({ error: 'x' }, { status: 404, statusText: 'Not Found' });
    // forkJoin cancela a requisição de eventos assim que a primeira falha.
    http.match((r) => r.url.endsWith('/events'));
    await fixture.whenStable();
    expect(el.textContent).toContain('Nenhum dado encontrado');
  });

  it('estado de erro quando a API falha, sem vazar detalhes', async () => {
    await search('dev-ana');
    http.expectOne((r) => r.url.endsWith('/summary')).flush('stack trace secreto', { status: 500, statusText: 'Server Error' });
    await fixture.whenStable();
    expect(el.textContent).toContain('A API encontrou um erro');
    expect(el.textContent).not.toContain('stack trace secreto');
    // forkJoin cancela a outra requisição pendente.
    http.match(() => true);
  });

  it('mostra os erros de validação devolvidos pela API (400)', async () => {
    await search('dev-ana');
    http
      .expectOne((r) => r.url.endsWith('/summary'))
      .flush({ errors: [{ field: 'month', message: 'deve estar no formato YYYY-MM' }] }, { status: 400, statusText: 'Bad Request' });
    await fixture.whenStable();
    expect(el.textContent).toContain('month: deve estar no formato YYYY-MM');
    http.match(() => true);
  });

  it('"Carregar mais" acrescenta a próxima página e some quando acaba', async () => {
    await search('dev-ana');
    await flush(summary, page(2, 'tok1'));
    expect(el.querySelectorAll('.events li').length).toBe(2);

    el.querySelector<HTMLButtonElement>('button.more')!.click();
    const req = http.expectOne((r) => r.url.endsWith('/events'));
    expect(req.request.params.get('next_token')).toBe('tok1');
    req.flush(page(1));
    await fixture.whenStable();

    expect(el.querySelectorAll('.events li').length).toBe(3);
    expect(el.querySelector('button.more')).toBeNull();
  });
});
