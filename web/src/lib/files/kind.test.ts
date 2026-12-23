// @ts-nocheck -- runs under node:test, and this project carries no node typings
import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { fileId, fileKind, isGone, isRaster, linkName } from './kind.ts';

describe('kind of a file by its name', () => {
	it('tells pictures, video, audio and the rest', () => {
		assert.equal(fileKind('a.PNG'), 'image');
		assert.equal(fileKind('a.jpeg'), 'image');
		assert.equal(fileKind('a.webp'), 'image');
		assert.equal(fileKind('a.svg'), 'file'); // never drawn as a picture
		assert.equal(fileKind('clip.mp4'), 'video');
		assert.equal(fileKind('clip.webm'), 'video');
		assert.equal(fileKind('song.mp3'), 'audio');
		assert.equal(fileKind('song.m4a'), 'audio');
		assert.equal(fileKind('song.wav'), 'audio');
		assert.equal(fileKind('report.pdf'), 'file');
		assert.equal(fileKind('archive.tar.gz'), 'file');
		assert.equal(fileKind('noextension'), 'file');
		assert.equal(fileKind('video.mp4.exe'), 'file');
	});
	it('takes a raster picture by its type first', () => {
		assert.equal(isRaster({ name: 'x', type: 'image/png' }), true);
		assert.equal(isRaster({ name: 'x.svg', type: 'image/svg+xml' }), false);
		assert.equal(isRaster({ name: 'x.png', type: '' }), true);
		assert.equal(isRaster({ name: 'x.pdf', type: 'application/pdf' }), false);
	});
	it('keeps a name usable as the text of a link', () => {
		assert.equal(linkName('a [1] b\\c.png'), 'a  1  b c.png');
		assert.equal(linkName('  '), 'file');
	});
});

describe('the address of an uploaded file', () => {
	const id = '0a1b2c3d-1111-4222-8333-444455556666';
	it('finds the id in the content address of a work item file and a page file', () => {
		assert.equal(fileId(`/api/v2/workspaces/acme/projects/web/work-items/12/attachments/${id}/content`), id);
		assert.equal(fileId(`/api/v2/workspaces/acme/pages/${id}/files/${id.toUpperCase()}/content`), id);
	});
	it('ignores everything else', () => {
		assert.equal(fileId('https://example.com/a.pdf'), null);
		assert.equal(fileId(`/api/v2/workspaces/acme/projects/web/work-items/12/attachments/${id}`), null);
		assert.equal(fileId('blob:http://x/1'), null);
		assert.equal(fileId(undefined), null);
	});
	it('says a file is gone when the loaded list lacks it or its address failed', () => {
		assert.equal(isGone(id, undefined), false); // list not loaded: nothing to say
		assert.equal(isGone(id, [{ id }]), false);
		assert.equal(isGone(id, [{ id: 'other' }]), true);
		assert.equal(isGone(id, [], new Set()), true);
		assert.equal(isGone(id, undefined, new Set([id])), true);
	});
});
