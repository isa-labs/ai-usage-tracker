import { HttpClient, HttpParams } from '@angular/common/http';
import { Injectable, inject } from '@angular/core';
import { Observable } from 'rxjs';

import { EventPage, Summary } from './models';

/**
 * Acesso à API. As chamadas vão para `/api/...` (mesma origem): o nginx do
 * container (e o proxy do `ng serve`) encaminha para a API Go, então não há
 * CORS e o endereço da API não fica embutido no código do navegador.
 */
@Injectable({ providedIn: 'root' })
export class UsageApi {
  private readonly http = inject(HttpClient);
  private readonly base = '/api';

  summary(developerId: string, month: string): Observable<Summary> {
    const params = new HttpParams().set('month', month);
    return this.http.get<Summary>(`${this.base}/developers/${encodeURIComponent(developerId)}/summary`, { params });
  }

  events(developerId: string, limit = 20, nextToken?: string): Observable<EventPage> {
    let params = new HttpParams().set('limit', limit);
    if (nextToken) {
      params = params.set('next_token', nextToken);
    }
    return this.http.get<EventPage>(`${this.base}/developers/${encodeURIComponent(developerId)}/events`, { params });
  }
}
