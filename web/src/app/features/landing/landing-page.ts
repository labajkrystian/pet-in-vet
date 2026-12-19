import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { MatButtonModule } from '@angular/material/button';
import { MatIconModule } from '@angular/material/icon';
import { RouterLink } from '@angular/router';

interface Audience {
  readonly id: string;
  readonly tab: string;
  readonly title: string;
  readonly text: string;
  readonly points: readonly string[];
  readonly icon: string;
  readonly img: string;
  readonly alt: string;
}

interface Faq {
  readonly q: string;
  readonly a: string;
}

/** Public marketing page shown at `/`. Static content only, no data or tokens. */
@Component({
  selector: 'app-landing-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [MatButtonModule, MatIconModule, RouterLink],
  templateUrl: './landing-page.html',
  styleUrl: './landing-page.scss',
})
export class LandingPage {
  protected readonly audiences: readonly Audience[] = [
    {
      id: 'owner',
      tab: 'Opiekun',
      title: 'Cała historia zdrowia pupila w kieszeni',
      text: 'Szczepienia, wizyty, leki i wyniki badań w jednym miejscu. Koniec z szukaniem książeczki zdrowia przed każdą wizytą.',
      points: ['Profil każdego zwierzaka', 'Wizyty i zabiegi na osi czasu', 'Dokumenty zawsze pod ręką'],
      icon: 'pets',
      img: 'landing/owner-pets.webp',
      alt: 'Opiekunka głaszcze psa, obok siedzi kot',
    },
    {
      id: 'reminders',
      tab: 'Przypomnienia',
      title: 'Nic nie umknie, nawet szczepienie co roku',
      text: 'Ustaw przypomnienia o szczepieniach, odrobaczaniu i kontrolach. Aplikacja przypomni, zanim termin minie.',
      points: ['Powiadomienia na telefonie', 'Cykliczne terminy', 'Spokój w kalendarzu'],
      icon: 'notifications',
      img: 'landing/clinic-building.webp',
      alt: 'Nowoczesna klinika weterynaryjna',
    },
    {
      id: 'vet',
      tab: 'Lecznica',
      title: 'Pełny obraz pacjenta od pierwszej minuty',
      text: 'Lekarz widzi dotychczasowe leczenie, uczulenia i szczepienia, więc diagnoza i decyzje są szybsze i bezpieczniejsze.',
      points: ['Czytelna historia leczenia', 'Mniej pytań w poczekalni', 'Wspólna wiedza opiekuna i lekarza'],
      icon: 'medical_services',
      img: 'landing/vet-exam.webp',
      alt: 'Lekarka weterynarii bada psa na stole zabiegowym',
    },
  ];

  protected readonly active = signal('owner');

  protected readonly features = [
    { icon: 'vaccines', title: 'Szczepienia', text: 'Rejestr szczepień z datami kolejnych dawek.' },
    { icon: 'event_note', title: 'Wizyty', text: 'Diagnozy, zalecenia i koszty uporządkowane w czasie.' },
    { icon: 'medication', title: 'Leki', text: 'Dawkowanie i czas trwania kuracji bez notatek na kartkach.' },
    { icon: 'description', title: 'Dokumenty', text: 'Wyniki badań i skany w jednym bezpiecznym miejscu.' },
    { icon: 'notifications_active', title: 'Przypomnienia', text: 'Powiadomienia o terminach, zanim o nich zapomnisz.' },
    { icon: 'lock', title: 'Prywatność', text: 'Dane zdrowotne są Twoje. Decydujesz, komu je pokazać.' },
  ] as const;

  protected readonly steps = [
    { n: '1', title: 'Dodaj pupila', text: 'Imię, gatunek, data urodzenia. Zajmuje minutę.' },
    { n: '2', title: 'Zapisz historię', text: 'Wprowadź dotychczasowe szczepienia i wizyty.' },
    { n: '3', title: 'Bądź na bieżąco', text: 'Przypomnienia dbają o resztę.' },
  ] as const;

  protected readonly faqs: readonly Faq[] = [
    {
      q: 'Czy petInVet jest darmowy?',
      a: 'Szczegóły planów podamy przed oficjalnym startem. Zostaw nam znać, jeśli chcesz być na bieżąco.',
    },
    {
      q: 'Czy mogę prowadzić kilka zwierząt?',
      a: 'Tak. Każdy pupil ma własny profil i własną historię zdrowia.',
    },
    {
      q: 'Kto widzi dane mojego zwierzaka?',
      a: 'Tylko Ty. Dane zdrowotne nie trafiają do logów, a dostęp dla innych osób włączasz świadomie.',
    },
    {
      q: 'Czy aplikacja działa na telefonie?',
      a: 'Tak, petInVet działa w przeglądarce oraz jako aplikacja mobilna na iOS i Androida.',
    },
  ];

  protected readonly current = () => this.audiences.find((a) => a.id === this.active()) ?? this.audiences[0];

  private readonly document = inject(DOCUMENT);

  /** Smooth-scrolls to a section; a plain `#id` link would resolve against `<base href="/">`. */
  protected jump(id: string): void {
    this.document.getElementById(id)?.scrollIntoView({ behavior: 'smooth' });
  }

  protected select(id: string): void {
    this.active.set(id);
  }
}
