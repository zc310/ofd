import gofd = require('@zc310/gofd');
import converter = require('@zc310/gofd/converter');

const result: Promise<Buffer> = gofd.converter.convert(Buffer.alloc(0), { to: 'pdf' });
const pages: Promise<Buffer[]> = converter.convertPages(Buffer.alloc(0), { to: 'png' });
void [result, pages];
