import {
  mapExtractedMenu,
  parseExtractedPrice,
  parseExtractedPriceChange,
} from '../MenuReviewEditor.transform';
import type { ExtractedMenu } from '@/api/business';

const menu = (price: string, addon: string): ExtractedMenu =>
  ({
    restaurant_name: 'R',
    currency: 'USD',
    categories: [
      {
        name: 'C',
        items: [
          {
            name: 'Item',
            description: '',
            category: 'C',
            allergens: [],
            price,
            add_ons: [{ name: 'Extra', price: addon }],
          },
        ],
      },
    ],
  }) as unknown as ExtractedMenu;

describe('mapExtractedMenu price parsing', () => {
  it('parses symbol/comma/thousands prices correctly', () => {
    // mapExtractedMenu returns MenuCategory[]; index [0] for the single category.
    expect(mapExtractedMenu(menu('$10', '0'), 'USD')[0].items[0].price).toBe(10);
    expect(mapExtractedMenu(menu('5,50', '0'), 'USD')[0].items[0].price).toBe(5.5);
    expect(mapExtractedMenu(menu('€8,90', '0'), 'USD')[0].items[0].price).toBe(8.9);
    expect(mapExtractedMenu(menu('1.250,00', '0'), 'USD')[0].items[0].price).toBe(1250);
  });

  it('parses add-on price changes', () => {
    expect(
      mapExtractedMenu(menu('0', '2,50'), 'USD')[0].items[0].options![0].price_change,
    ).toBe(2.5);
  });

  it('retains extracted dietary tags for sanitization review', () => {
    const extracted = menu('10', '0');
    extracted.categories[0].items[0].dietary_tags = ['vegan', 'keto'];
    expect(mapExtractedMenu(extracted, 'USD')[0].items[0].dietary_tags).toEqual([
      'vegan',
      'keto',
    ]);
  });

  it.each([
    ['1,200', 'USD', 1200],
    ['$12.000', 'ARS', 12000],
    ['$ 1.250', 'CLP', 1250],
    ['R$ 45', 'BRL', 45],
    ['R$ 45,50', 'BRL', 45.5],
    ['120 kr', 'SEK', 120],
    ['kr. 95', 'DKK', 95],
    ['12.50 USD', 'USD', 12.5],
    ['12,-', 'EUR', 12],
    ['1 250 Ft', 'HUF', 1250],
    ['Rp 25.000', 'IDR', 25000],
    ['0.500', 'KWD', 0.5],
    ['1.250', 'KWD', 1.25],
    ['15.000', 'IQD', 15000],
    ['15,000', 'IQD', 15000],
    ['', 'USD', 0],
    ['Market price', 'USD', 0],
  ])('reads the printed price %p in %s', (text, currency, value) => {
    expect(parseExtractedPrice(text, currency)).toBe(value);
  });

  it.each([
    ['10 / 15', 'USD'],
    ['S 10 L 14', 'USD'],
    ['12.345,6789', 'USD'],
    ['1,250', 'KWD'],
  ])('does not guess %p in %s', (text, currency) => {
    expect(parseExtractedPrice(text, currency)).toBeNull();
  });

  it.each([
    ['-3.00', 'USD', -3],
    ['-$2', 'USD', -2],
    ['$-2', 'USD', -2],
    ['\u2212 3,50 \u20ac', 'EUR', -3.5],
    ['-R$ 1.500', 'BRL', -1500],
    ['kr -20', 'SEK', -20],
    ['Half portion -$3.00', 'USD', -3],
    ['+$2', 'USD', 2],
    ['Bacon - $3', 'USD', 3],
    ['12,-', 'EUR', 12],
    ['-0', 'USD', 0],
    ['10-15', 'USD', null],
  ])('reads the add-on price %p in %s as %p', (text, currency, value) => {
    expect(parseExtractedPriceChange(text, currency)).toBe(value);
  });

  it('imports a discount add-on as a discount, and a dish price without a sign', () => {
    const item = mapExtractedMenu(menu('-12', '-3.00'), 'USD')[0].items[0];
    expect(item.options![0].price_change).toBe(-3);
    expect(item.price).toBe(12);
  });

  it('stamps items with the venue currency, not the printed symbol', () => {
    const extracted = { ...menu('10', '1.500'), currency: '$' };
    const item = mapExtractedMenu(extracted, 'ARS')[0].items[0];
    expect(item.currency).toBe('ARS');
    expect(item.options![0].price_change).toBe(1500);
  });
});
