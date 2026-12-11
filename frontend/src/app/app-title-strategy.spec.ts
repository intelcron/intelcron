import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Title } from '@angular/platform-browser';
import { provideRouter, Router, TitleStrategy } from '@angular/router';
import { AppTitleStrategy } from './app-title-strategy';
import { AuthService } from './data-access/auth';

@Component({ template: '' })
class Blank {}

describe('AppTitleStrategy', () => {
  it("titles tabs '<page> · <app name>', IntelCron unless the instance has its own name", async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'queries', title: 'Queries', component: Blank },
          { path: 'observables', title: 'Observables', component: Blank },
          { path: 'untitled', component: Blank },
        ]),
        { provide: TitleStrategy, useClass: AppTitleStrategy },
        provideHttpClient(),
        provideHttpClientTesting(),
      ],
    });
    const router = TestBed.inject(Router);
    const title = TestBed.inject(Title);

    await router.navigateByUrl('/queries');
    expect(title.getTitle()).toBe('Queries · IntelCron');

    const config = TestBed.inject(AuthService).authConfig();
    TestBed.inject(HttpTestingController)
      .expectOne('/api/v1/auth-config')
      .flush({ passwordSignIn: 'everyone', appName: 'Acme Exposure Watch' });
    await config;
    await router.navigateByUrl('/observables');
    expect(title.getTitle()).toBe('Observables · Acme Exposure Watch');
    await router.navigateByUrl('/untitled');
    expect(title.getTitle()).toBe('Acme Exposure Watch');
  });
});
