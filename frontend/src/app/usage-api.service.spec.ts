import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';

import { UsageApi } from './usage-api.service';

describe('UsageApi', () => {
  let api: UsageApi;
  let http: HttpTestingController;

  beforeEach(() => {
    TestBed.configureTestingModule({ providers: [provideHttpClient(), provideHttpClientTesting()] });
    api = TestBed.inject(UsageApi);
    http = TestBed.inject(HttpTestingController);
  });

  afterEach(() => http.verify());

  it('consulta o resumo enviando o mês como query param', () => {
    api.summary('dev-ana', '2026-12').subscribe();
    const req = http.expectOne((r) => r.url === '/api/developers/dev-ana/summary');
    expect(req.request.method).toBe('GET');
    expect(req.request.params.get('month')).toBe('2026-12');
    req.flush({});
  });

  it('codifica o developer_id na URL (nada de "../" ou "?" escapando do caminho)', () => {
    api.events('a/../b?x=1', 20).subscribe();
    const req = http.expectOne((r) => r.url.startsWith('/api/developers/'));
    expect(req.request.url).toBe('/api/developers/a%2F..%2Fb%3Fx%3D1/events');
    req.flush({ items: [] });
  });

  it('envia limit e, quando houver, next_token', () => {
    api.events('dev-ana', 20).subscribe();
    const first = http.expectOne('/api/developers/dev-ana/events?limit=20');
    expect(first.request.params.has('next_token')).toBe(false);
    first.flush({ items: [] });

    api.events('dev-ana', 20, 'abc').subscribe();
    const second = http.expectOne('/api/developers/dev-ana/events?limit=20&next_token=abc');
    second.flush({ items: [] });
  });
});
