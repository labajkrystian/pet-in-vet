import { provideHttpClient } from '@angular/common/http';
import { HttpTestingController, provideHttpClientTesting } from '@angular/common/http/testing';
import { TestBed } from '@angular/core/testing';
import { Camera } from '@capacitor/camera';
import { Capacitor } from '@capacitor/core';
import { render, screen } from '@testing-library/angular';
import userEvent from '@testing-library/user-event';
import { provideApi } from '../../api/provide-api';
import { DocumentsPanel } from './documents-panel';

vi.mock('@capacitor/camera', () => ({
  Camera: { getPhoto: vi.fn() },
  CameraResultType: { Uri: 'uri' },
  CameraSource: { Camera: 'CAMERA' },
}));

const T ='2026-01-01T00:00:00Z';
const MB = 1024 * 1024;
const doc = {
  id: 'd1',
  petId: 'p1',
  kind: 'invoice',
  filename: 'blood.pdf',
  contentType: 'application/pdf',
  sizeBytes: 10 * MB,
  createdBy: 'u1',
  updatedBy: 'u1',
  createdAt: T,
  updatedAt: T,
};

async function open() {
  await render(DocumentsPanel, {
    inputs: { petId: 'p1', canEdit: true },
    providers: [provideHttpClient(), provideHttpClientTesting(), provideApi('')],
  });
  const http = TestBed.inject(HttpTestingController);
  http.expectOne((r) => r.url === '/api/v1/pets/p1/documents').flush({ items: [], page: {} });
  http.expectOne((r) => r.url === '/api/v1/pets/p1/visits').flush({ items: [], page: {} });
  return http;
}

describe('documents panel', () => {
  it('uploads a 10 MB PDF via presigned URL, lists it and opens it', async () => {
    const http = await open();
    const file = new File([new Uint8Array(10 * MB)], 'blood.pdf', { type: 'application/pdf' });
    await userEvent.upload(screen.getByLabelText('File'), file);
    await userEvent.click(screen.getByRole('button', { name: 'Upload' }));

    const up = http.expectOne('/api/v1/pets/p1/documents/upload-url');
    expect(up.request.body).toEqual({
      filename: 'blood.pdf',
      contentType: 'application/pdf',
      sizeBytes: file.size,
    });
    up.flush({
      documentId: 'd1',
      uploadUrl: 'http://minio/x',
      headers: { 'Content-Type': 'application/pdf' },
      expiresAt: T,
    });

    const put = http.expectOne('http://minio/x');
    expect(put.request.method).toBe('PUT');
    put.flush(null);

    const conf = http.expectOne('/api/v1/pets/p1/documents');
    expect(conf.request.body.documentId).toBe('d1');
    expect(conf.request.body.kind).toBe('invoice');
    conf.flush(doc);
    expect(await screen.findByText('blood.pdf')).toBeTruthy();

    const opened = vi.spyOn(window, 'open').mockReturnValue(null);
    await userEvent.click(screen.getByRole('button', { name: 'Open' }));
    http
      .expectOne('/api/v1/pets/p1/documents/d1/download-url')
      .flush({ url: 'http://minio/get', expiresAt: T });
    expect(opened).toHaveBeenCalledWith('http://minio/get', '_blank', 'noopener');
  });

  it('hides Take photo on the web', async () => {
    await open();
    expect(screen.queryByRole('button', { name: 'Take photo' })).toBeNull();
  });

  it('uploads a camera photo as a document attached to the chosen visit (native)', async () => {
    vi.spyOn(Capacitor, 'isNativePlatform').mockReturnValue(true);
    vi.mocked(Camera.getPhoto).mockResolvedValue({
      webPath: 'blob:photo',
      format: 'jpeg',
      saved: false,
    });
    const blob = new Blob([new Uint8Array(1000)], { type: 'image/jpeg' });
    vi.spyOn(globalThis, 'fetch').mockResolvedValue({ blob: () => Promise.resolve(blob) } as Response);
    await render(DocumentsPanel, {
      inputs: { petId: 'p1', canEdit: true },
      providers: [provideHttpClient(), provideHttpClientTesting(), provideApi('')],
    });
    const h = TestBed.inject(HttpTestingController);
    h.expectOne((r) => r.url === '/api/v1/pets/p1/documents').flush({ items: [], page: {} });
    h.expectOne((r) => r.url === '/api/v1/pets/p1/visits').flush({
      items: [{ id: 'v1', visitedOn: '2026-01-01', reason: 'Checkup' }],
      page: {},
    });

    await userEvent.click(await screen.findByRole('button', { name: 'Take photo' }));
    await userEvent.selectOptions(screen.getByLabelText('Visit'), 'v1');
    const upload = screen.getByRole('button', { name: 'Upload' });
    await vi.waitFor(() => expect((upload as HTMLButtonElement).disabled).toBe(false));
    await userEvent.click(upload);

    const up = h.expectOne('/api/v1/pets/p1/documents/upload-url');
    expect(up.request.body.filename).toMatch(/^photo-\d+\.jpeg$/);
    expect(up.request.body.contentType).toBe('image/jpeg');
    up.flush({
      documentId: 'd2',
      uploadUrl: 'http://minio/p',
      headers: { 'Content-Type': 'image/jpeg' },
      expiresAt: T,
    });
    h.expectOne('http://minio/p').flush(null);
    const conf = h.expectOne('/api/v1/pets/p1/documents');
    expect(conf.request.body.visitId).toBe('v1');
    expect(conf.request.body.documentId).toBe('d2');
  });

  it('rejects files over 20 MB', async () => {
    await open();
    const big = new File([new Uint8Array(21 * MB)], 'big.pdf', { type: 'application/pdf' });
    await userEvent.upload(screen.getByLabelText('File'), big);
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect((screen.getByRole('button', { name: 'Upload' }) as HTMLButtonElement).disabled).toBe(true);
  });
});
