-- +goose Up
CREATE TABLE bookstores (
    id text PRIMARY KEY CHECK (id ~ '^[a-z0-9-]+$'),
    name text NOT NULL CHECK (name <> ''),
    region text NOT NULL CHECK (region IN ('thailand', 'global')),
    text_url text NOT NULL
        CHECK (text_url ~ '^https://[a-z0-9.-]+/([^{}[:space:]]|\{title\}|\{author\})*$' AND text_url LIKE '%{title}%'),
    isbn_url text
        CHECK (isbn_url ~ '^https://[a-z0-9.-]+/([^{}[:space:]]|\{isbn\})*$' AND isbn_url LIKE '%{isbn}%'),
    affiliate_url text
        CHECK (affiliate_url ~ '^https://[a-z0-9.-]+/([^{}[:space:]]|\{url\})*$' AND affiliate_url LIKE '%{url}%'),
    sort_order integer NOT NULL,
    enabled boolean NOT NULL DEFAULT true
);
INSERT INTO bookstores (sort_order, id, name, region, isbn_url, text_url) VALUES
    (10, 'naiin', 'Naiin', 'thailand',
        'https://www.naiin.com/search-result?title={isbn}',
        'https://www.naiin.com/search-result?title={title}%20{author}'),
    (20, 'se-ed', 'SE-ED', 'thailand',
        'https://m.se-ed.com/Search/Result/keyword?key={isbn}',
        'https://m.se-ed.com/Search/Result/keyword?key={title}%20{author}'),
    (30, 'kinokuniya-th', 'Kinokuniya Thailand', 'thailand',
        'https://thailand.kinokuniya.com/products?keywords={isbn}',
        'https://thailand.kinokuniya.com/products?keywords={title}%20{author}'),
    (40, 'shopee-th', 'Shopee', 'thailand',
        NULL,
        'https://shopee.co.th/search?keyword={title}%20{author}'),
    (50, 'amazon', 'Amazon', 'global',
        'https://www.amazon.com/s?k={isbn}&i=stripbooks',
        'https://www.amazon.com/s?k={title}%20{author}&i=stripbooks'),
    (60, 'bookshop-org', 'Bookshop.org', 'global',
        'https://bookshop.org/search?keywords={isbn}',
        'https://bookshop.org/search?keywords={title}%20{author}');

-- +goose Down
DROP TABLE bookstores;
