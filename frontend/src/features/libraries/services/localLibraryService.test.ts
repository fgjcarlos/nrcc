import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/shared/lib/api';
import { localLibraryService } from './localLibraryService';

const info = { alias: 'sensorKit', entryPoint: 'index.js', size: 12, updatedAt: '2025-03-08T12:00:00Z' };

beforeEach(() => vi.restoreAllMocks());

describe('localLibraryService.register', () => {
  it.each([
    ['single', 'module.js'],
    ['zip', 'module.zip'],
  ] as const)('sends a %s upload in the single `file` field', async (kind, filename) => {
    const put = vi.spyOn(api, 'put').mockResolvedValue({ data: { data: info } } as never);
    const file = new File(['content'], filename);
    await localLibraryService.register('sensorKit', kind, [file]);

    expect(put).toHaveBeenCalledWith('/libraries/local/sensorKit', expect.any(FormData), expect.objectContaining({
      headers: { 'Content-Type': 'multipart/form-data' },
    }));
    const form = put.mock.calls[0][1] as FormData;
    expect(form.get('kind')).toBe(kind);
    expect((form.get('file') as File).name).toBe(filename);
    expect(form.get('entryPoint')).toBeNull();
    expect(form.get('exposePackage')).toBeNull();
  });

  it('sends directory entries as file:<relative path>, stripping only the selected top folder', async () => {
    const put = vi.spyOn(api, 'put').mockResolvedValue({ data: { data: info } } as never);
    const source = new File(['content'], 'main.js');
    Object.defineProperty(source, 'webkitRelativePath', { value: 'picked-folder/src/main.js' });
    await localLibraryService.register('sensorKit', 'directory', [source], 'src/main.js');

    const form = put.mock.calls[0][1] as FormData;
    expect(form.get('kind')).toBe('directory');
    expect(form.get('entryPoint')).toBe('src/main.js');
    expect((form.get('file:src/main.js') as File).name).toBe('main.js');
    expect(form.get('file:picked-folder/src/main.js')).toBeNull();
  });

  it('opts package directories into Modules exposure only when requested', async () => {
    const put = vi.spyOn(api, 'put').mockResolvedValue({ data: { data: { ...info, packageName: 'sensor-kit' } } } as never);
    await localLibraryService.register('sensorKit', 'directory', [new File(['{}'], 'package.json')], undefined, true);

    expect((put.mock.calls[0][1] as FormData).get('exposePackage')).toBe('true');
  });

  it('does not send package exposure for a single-file upload', async () => {
    const put = vi.spyOn(api, 'put').mockResolvedValue({ data: { data: info } } as never);
    await localLibraryService.register('sensorKit', 'single', [new File(['content'], 'module.js')], undefined, true);

    expect((put.mock.calls[0][1] as FormData).get('exposePackage')).toBeNull();
  });
});
