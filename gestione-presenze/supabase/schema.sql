-- =====================================================================
-- Gestione Presenze — database cloud (Supabase / PostgreSQL)
-- Tutti i dati sono accessibili SOLO tramite le funzioni gp_* qui sotto,
-- che controllano la sessione e il ruolo. Le tabelle hanno RLS attivo
-- senza policy: la chiave pubblica dell'app non può leggerle direttamente.
-- Lo script si può eseguire più volte (idempotente).
-- =====================================================================

create schema if not exists extensions;
create extension if not exists pgcrypto with schema extensions;

create table if not exists gp_users (
  username text primary key,
  name     text not null,
  role     text not null check (role in ('admin','staff')),
  pw_hash  text not null
);
create table if not exists gp_sessions (
  token    text primary key,
  username text not null references gp_users on delete cascade,
  expires  timestamptz not null
);
create table if not exists gp_entries (
  username   text not null references gp_users on delete cascade,
  day        date not null,
  type       text not null check (type in ('ferie','permesso','malattia','assenza','presenza')),
  note       text not null default '',
  updated_at timestamptz not null default now(),
  updated_by text not null,
  primary key (username, day)
);
create table if not exists gp_calendar (
  day   date primary key,
  kind  text not null check (kind in ('festivo','chiusura')),
  descr text not null
);
create table if not exists gp_notifications (
  id         bigserial primary key,
  created_at timestamptz not null default now(),
  username   text not null,
  name       text not null,
  kind       text not null,           -- inserita | annullata | test
  type       text not null default '',
  dfrom      date,
  dto        date,
  days       int not null default 0,
  note       text not null default ''
);
create table if not exists gp_notif_read (
  notif_id bigint not null references gp_notifications on delete cascade,
  username text not null,
  primary key (notif_id, username)
);
create table if not exists gp_push_subs (
  endpoint text primary key,
  username text not null references gp_users on delete cascade,
  p256dh   text not null,
  auth     text not null,
  device   text not null default '',
  added    timestamptz not null default now()
);
create table if not exists gp_config (
  key   text primary key,
  value text not null
);
create table if not exists gp_login_fail (
  username text primary key,
  n        int not null default 0,
  last     timestamptz not null default now(),
  until    timestamptz
);

do $$
declare t text;
begin
  foreach t in array array['gp_users','gp_sessions','gp_entries','gp_calendar','gp_notifications','gp_notif_read','gp_push_subs','gp_config','gp_login_fail'] loop
    execute format('alter table %I enable row level security', t);
    execute format('revoke all on %I from public', t);
    if exists (select 1 from pg_roles where rolname = 'anon') then execute format('revoke all on %I from anon', t); end if;
    if exists (select 1 from pg_roles where rolname = 'authenticated') then execute format('revoke all on %I from authenticated', t); end if;
  end loop;
end $$;

-- ---------------------------------------------------------------------
-- Funzioni di supporto (non richiamabili dall'app)
-- ---------------------------------------------------------------------
create or replace function gp_today() returns date language sql stable
as $$ select (now() at time zone 'Europe/Rome')::date $$;

create or replace function gp_fmt(t timestamptz) returns text language sql stable
as $$ select to_char(t at time zone 'Europe/Rome', 'YYYY-MM-DD HH24:MI') $$;

create or replace function gp_session(p_token text) returns gp_users
language plpgsql security definer set search_path = public, extensions as $$
declare u gp_users;
begin
  select g.* into u from gp_sessions s join gp_users g using (username)
   where s.token = p_token and s.expires > now();
  if not found then raise exception 'SESSIONE_SCADUTA'; end if;
  return u;
end $$;

create or replace function gp_admin(p_token text) returns gp_users
language plpgsql security definer set search_path = public, extensions as $$
declare u gp_users := gp_session(p_token);
begin
  if u.role <> 'admin' then raise exception 'Funzione riservata agli amministratori'; end if;
  return u;
end $$;

create or replace function gp_is_work(d date) returns boolean language sql stable
set search_path = public as $$
  select extract(isodow from d) < 6 and not exists (select 1 from gp_calendar where day = d)
$$;

create or replace function gp_entry_json(e gp_entries) returns json language sql stable as $$
  select json_build_object('user', e.username, 'date', e.day, 'type', e.type, 'note', e.note,
                           'updatedAt', gp_fmt(e.updated_at), 'updatedBy', e.updated_by)
$$;

create or replace function gp_add_holidays(y int) returns int
language plpgsql security definer set search_path = public as $$
declare a int; b int; c int; d int; e int; f int; g int; h int; i int; k int; l int; m int; mo int; dy int;
        easter date; n int := 0; r record;
begin
  a := y % 19; b := y / 100; c := y % 100; d := b / 4; e := b % 4; f := (b + 8) / 25; g := (b - f + 1) / 3;
  h := (19*a + b - d - g + 15) % 30; i := c / 4; k := c % 4; l := (32 + 2*e + 2*i - h - k) % 7; m := (a + 11*h + 22*l) / 451;
  mo := (h + l - 7*m + 114) / 31; dy := ((h + l - 7*m + 114) % 31) + 1;
  easter := make_date(y, mo, dy);
  for r in select * from (values
      (make_date(y,1,1),'Capodanno'), (make_date(y,1,6),'Epifania'), (easter,'Pasqua'), (easter + 1,'Lunedì dell''Angelo'),
      (make_date(y,4,25),'Festa della Liberazione'), (make_date(y,5,1),'Festa del Lavoro'), (make_date(y,6,2),'Festa della Repubblica'),
      (make_date(y,8,15),'Ferragosto'), (make_date(y,11,1),'Ognissanti'), (make_date(y,12,8),'Immacolata Concezione'),
      (make_date(y,12,25),'Natale'), (make_date(y,12,26),'Santo Stefano')) v(dd, ds)
    union all select make_date(y,10,4), 'San Francesco d''Assisi' where y >= 2026  -- L. 151/2025
  loop
    insert into gp_calendar(day, kind, descr) values (r.dd, 'festivo', r.ds) on conflict (day) do nothing;
    if found then n := n + 1; end if;
  end loop;
  return n;
end $$;

-- ---------------------------------------------------------------------
-- Accesso
-- ---------------------------------------------------------------------
create or replace function gp_login(p_user text, p_pass text, p_remember boolean default true) returns json
language plpgsql security definer set search_path = public, extensions as $$
declare k text := lower(trim(coalesce(p_user, ''))); u gp_users; f gp_login_fail; tok text;
begin
  delete from gp_sessions where expires < now();
  select * into f from gp_login_fail where username = k;
  if found and f.until is not null and f.until > now() then
    return json_build_object('error', 'Troppi tentativi errati: riprovare tra qualche minuto');
  end if;
  select * into u from gp_users where lower(username) = k;
  if not found or u.pw_hash <> crypt(coalesce(p_pass, ''), u.pw_hash) then
    insert into gp_login_fail as lf (username, n, last) values (k, 1, now())
    on conflict (username) do update set
      n = case when lf.last < now() - interval '15 minutes' then 1 else lf.n + 1 end,
      last = now();
    update gp_login_fail set until = now() + interval '10 minutes', n = 0 where username = k and n >= 8;
    perform pg_sleep(0.5);
    return json_build_object('error', 'Nome utente o password errati');
  end if;
  delete from gp_login_fail where username = k;
  tok := encode(gen_random_bytes(24), 'hex');
  insert into gp_sessions values (tok, u.username, now() + case when p_remember then interval '60 days' else interval '12 hours' end);
  return json_build_object('token', tok, 'user', json_build_object('username', u.username, 'name', u.name, 'role', u.role));
end $$;

create or replace function gp_logout(p_token text) returns json
language sql security definer set search_path = public as $$
  delete from gp_sessions where token = p_token; select json_build_object('ok', true);
$$;

create or replace function gp_me(p_token text) returns json
language plpgsql security definer set search_path = public, extensions as $$
declare u gp_users := gp_session(p_token);
begin
  return json_build_object('user', json_build_object('username', u.username, 'name', u.name, 'role', u.role),
    'today', gp_today(), 'defaultPassword', u.pw_hash = crypt(u.username, u.pw_hash));
end $$;

create or replace function gp_password(p_token text, p_old text, p_new text) returns json
language plpgsql security definer set search_path = public, extensions as $$
declare u gp_users := gp_session(p_token);
begin
  if u.pw_hash <> crypt(coalesce(p_old, ''), u.pw_hash) then raise exception 'La password attuale non è corretta'; end if;
  if length(coalesce(p_new, '')) < 6 then raise exception 'La nuova password deve avere almeno 6 caratteri'; end if;
  update gp_users set pw_hash = crypt(p_new, gen_salt('bf')) where username = u.username;
  delete from gp_sessions where username = u.username and token <> p_token;
  return json_build_object('ok', true);
end $$;

create or replace function gp_users_list(p_token text) returns json
language plpgsql security definer set search_path = public as $$
begin
  perform gp_admin(p_token);
  return (select coalesce(json_agg(json_build_object('username', username, 'name', name, 'role', role)
          order by role, name), '[]') from gp_users);
end $$;

create or replace function gp_reset_password(p_token text, p_username text) returns json
language plpgsql security definer set search_path = public, extensions as $$
begin
  perform gp_admin(p_token);
  update gp_users set pw_hash = crypt(username, gen_salt('bf')) where username = p_username;
  if not found then raise exception 'Utente non trovato'; end if;
  delete from gp_sessions where username = p_username;
  return json_build_object('ok', true);
end $$;

-- ---------------------------------------------------------------------
-- Presenze e assenze
-- ---------------------------------------------------------------------
create or replace function gp_entries_get(p_token text, p_from date, p_to date, p_user text default null) returns json
language plpgsql security definer set search_path = public as $$
declare u gp_users := gp_session(p_token); target text;
begin
  target := case when u.role = 'admin' then nullif(p_user, '') else u.username end;
  return json_build_object(
    'entries', (select coalesce(json_agg(gp_entry_json(e) order by e.day, e.username), '[]') from gp_entries e
                 where e.day between p_from and p_to and (target is null or e.username = target)),
    'calendar', (select coalesce(json_agg(json_build_object('date', day, 'kind', kind, 'desc', descr) order by day), '[]')
                 from gp_calendar where day between p_from and p_to));
end $$;

create or replace function gp_absence_add(p_token text, p_user text, p_from date, p_to date, p_type text, p_note text) returns json
language plpgsql security definer set search_path = public as $$
declare u gp_users := gp_session(p_token); t gp_users; d date; n int := 0; first date; last date; note text := left(trim(coalesce(p_note, '')), 500);
begin
  t := u;
  if u.role = 'admin' and coalesce(p_user, '') <> '' then
    select * into t from gp_users where username = p_user;
    if not found then raise exception 'Utente non valido'; end if;
  end if;
  p_to := coalesce(p_to, p_from);
  if p_from is null or p_to < p_from then raise exception 'Date non valide'; end if;
  if p_to - p_from > 366 then raise exception 'Intervallo troppo ampio (massimo un anno)'; end if;
  if p_type not in ('ferie','permesso','malattia','assenza') then raise exception 'Tipo di assenza non valido'; end if;
  if p_type = 'assenza' and note = '' then raise exception 'Indicare il motivo dell''assenza'; end if;
  for d in select generate_series(p_from, p_to, interval '1 day')::date loop
    if gp_is_work(d) then
      insert into gp_entries (username, day, type, note, updated_at, updated_by) values (t.username, d, p_type, note, now(), u.username)
      on conflict (username, day) do update set type = excluded.type, note = excluded.note, updated_at = now(), updated_by = excluded.updated_by;
      n := n + 1; first := coalesce(first, d); last := d;
    end if;
  end loop;
  if n = 0 then raise exception 'Nel periodo indicato non ci sono giorni lavorativi (solo weekend, festivi o chiusure)'; end if;
  if u.role <> 'admin' then
    insert into gp_notifications (username, name, kind, type, dfrom, dto, days, note) values (t.username, t.name, 'inserita', p_type, first, last, n, note);
  end if;
  return json_build_object('days', n);
end $$;

create or replace function gp_absence_delete(p_token text, p_user text, p_from date, p_to date) returns json
language plpgsql security definer set search_path = public as $$
declare u gp_users := gp_session(p_token); t gp_users; n int; first date; last date; typ text;
begin
  t := u;
  if u.role = 'admin' and coalesce(p_user, '') <> '' then
    select * into t from gp_users where username = p_user;
    if not found then raise exception 'Utente non valido'; end if;
  end if;
  p_to := coalesce(p_to, p_from);
  with del as (delete from gp_entries where username = t.username and day between p_from and p_to
                 and type in ('ferie','permesso','malattia','assenza') returning day, type)
  select count(*), min(day), max(day), max(type) into n, first, last, typ from del;
  if n = 0 then raise exception 'Nessuna assenza da annullare nel periodo'; end if;
  if u.role <> 'admin' then
    insert into gp_notifications (username, name, kind, type, dfrom, dto, days) values (t.username, t.name, 'annullata', typ, first, last, n);
  end if;
  return json_build_object('days', n);
end $$;

create or replace function gp_entry_set(p_token text, p_user text, p_date date, p_type text, p_note text) returns json
language plpgsql security definer set search_path = public as $$
declare a gp_users := gp_admin(p_token);
begin
  if not exists (select 1 from gp_users where username = p_user) then raise exception 'Utente non valido'; end if;
  if p_type = 'presenza' and gp_is_work(p_date) then
    delete from gp_entries where username = p_user and day = p_date;  -- torna alla presenza automatica
  elsif p_type in ('presenza','ferie','permesso','malattia','assenza') then
    insert into gp_entries values (p_user, p_date, p_type, left(trim(coalesce(p_note, '')), 500), now(), a.username)
    on conflict (username, day) do update set type = excluded.type, note = excluded.note, updated_at = now(), updated_by = excluded.updated_by;
  else
    raise exception 'Tipo non valido';
  end if;
  return json_build_object('ok', true);
end $$;

create or replace function gp_entry_delete(p_token text, p_user text, p_date date) returns json
language plpgsql security definer set search_path = public as $$
begin
  perform gp_admin(p_token);
  delete from gp_entries where username = p_user and day = p_date;
  return json_build_object('ok', true);
end $$;

-- ---------------------------------------------------------------------
-- Festivi e chiusure
-- ---------------------------------------------------------------------
create or replace function gp_calendar_year(p_token text, p_year int) returns json
language plpgsql security definer set search_path = public as $$
begin
  perform gp_session(p_token);
  return (select coalesce(json_agg(json_build_object('date', day, 'kind', kind, 'desc', descr) order by day), '[]')
          from gp_calendar where extract(year from day) = p_year);
end $$;

create or replace function gp_calendar_add(p_token text, p_from date, p_to date, p_kind text, p_desc text) returns json
language plpgsql security definer set search_path = public as $$
declare d date; n int := 0; old text;
begin
  perform gp_admin(p_token);
  p_to := coalesce(p_to, p_from);
  if p_from is null or p_to < p_from or p_to - p_from > 400 then raise exception 'Date non valide'; end if;
  if p_kind not in ('festivo','chiusura') then raise exception 'Tipo non valido'; end if;
  if trim(coalesce(p_desc, '')) = '' then raise exception 'Inserire una descrizione'; end if;
  for d in select generate_series(p_from, p_to, interval '1 day')::date loop
    select kind into old from gp_calendar where day = d;
    if old = 'festivo' and p_from <> p_to then continue; end if;  -- una chiusura su più giorni non sostituisce i festivi
    insert into gp_calendar values (d, p_kind, left(trim(p_desc), 120))
    on conflict (day) do update set kind = excluded.kind, descr = excluded.descr;
    n := n + 1;
  end loop;
  return json_build_object('added', n);
end $$;

create or replace function gp_calendar_delete(p_token text, p_date date) returns json
language plpgsql security definer set search_path = public as $$
begin
  perform gp_admin(p_token);
  delete from gp_calendar where day = p_date;
  return json_build_object('ok', true);
end $$;

create or replace function gp_holidays(p_token text, p_year int) returns json
language plpgsql security definer set search_path = public as $$
begin
  perform gp_admin(p_token);
  if p_year < 2000 or p_year > 2100 then raise exception 'Anno non valido'; end if;
  return json_build_object('added', gp_add_holidays(p_year));
end $$;

-- ---------------------------------------------------------------------
-- Notifiche
-- ---------------------------------------------------------------------
create or replace function gp_notifications_get(p_token text, p_count_only boolean default false) returns json
language plpgsql security definer set search_path = public as $$
declare a gp_users := gp_admin(p_token); unread int;
begin
  select count(*) into unread from gp_notifications n
   where n.kind <> 'test' and not exists (select 1 from gp_notif_read r where r.notif_id = n.id and r.username = a.username);
  if p_count_only then return json_build_object('unread', unread); end if;
  return json_build_object('unread', unread, 'items', (
    select coalesce(json_agg(x order by x.id desc), '[]') from (
      select n.id, gp_fmt(n.created_at) as time, n.username as user, n.name, n.kind, n.type, n.dfrom as from, n.dto as to, n.days, n.note,
             exists (select 1 from gp_notif_read r where r.notif_id = n.id and r.username = a.username) as read
        from gp_notifications n where n.kind <> 'test' order by n.id desc limit 200) x));
end $$;

create or replace function gp_notifications_read(p_token text) returns json
language plpgsql security definer set search_path = public as $$
declare a gp_users := gp_admin(p_token);
begin
  insert into gp_notif_read select id, a.username from gp_notifications on conflict do nothing;
  return json_build_object('ok', true);
end $$;

create or replace function gp_push(p_token text, p_action text, p_endpoint text default null, p_p256dh text default null, p_auth text default null, p_device text default null) returns json
language plpgsql security definer set search_path = public as $$
declare a gp_users := gp_admin(p_token);
begin
  if p_action = 'key' then
    return json_build_object('publicKey', (select value from gp_config where key = 'vapid_public'),
                             'devices', (select count(*) from gp_push_subs where username = a.username));
  elsif p_action = 'subscribe' then
    if p_endpoint !~ '^https://' or coalesce(p_p256dh, '') = '' or coalesce(p_auth, '') = '' then raise exception 'Iscrizione non valida'; end if;
    insert into gp_push_subs values (p_endpoint, a.username, p_p256dh, p_auth, left(coalesce(p_device, ''), 80), now())
    on conflict (endpoint) do update set username = excluded.username, p256dh = excluded.p256dh, auth = excluded.auth, device = excluded.device;
  elsif p_action = 'unsubscribe' then
    delete from gp_push_subs where endpoint = p_endpoint;
  elsif p_action = 'test' then
    if not exists (select 1 from gp_push_subs where username = a.username) then raise exception 'Nessun dispositivo iscritto alle notifiche'; end if;
    insert into gp_notifications (username, name, kind) values (a.username, a.name, 'test');
  else
    raise exception 'Azione non valida';
  end if;
  return json_build_object('ok', true);
end $$;

-- invio delle notifiche push: ogni nuova notifica chiama la funzione cloud "notify"
create or replace function gp_notify_trigger() returns trigger
language plpgsql security definer set search_path = public as $$
declare url text; sec text;
begin
  select value into url from gp_config where key = 'function_url';
  select value into sec from gp_config where key = 'function_secret';
  if url is not null then
    begin
      execute 'select net.http_post(url := $1, body := $2, headers := $3, timeout_milliseconds := 5000)'
        using url, jsonb_build_object('id', new.id), jsonb_build_object('Content-Type', 'application/json', 'x-gp-secret', sec);
    exception when others then
      raise warning 'Notifica push non avviata: %', sqlerrm;
    end;
  end if;
  return new;
end $$;
drop trigger if exists gp_notify on gp_notifications;
create trigger gp_notify after insert on gp_notifications for each row execute function gp_notify_trigger();

-- ---------------------------------------------------------------------
-- Report
-- ---------------------------------------------------------------------
create or replace function gp_report_data(p_token text, p_from date, p_to date, p_user text default null) returns json
language plpgsql security definer set search_path = public as $$
begin
  perform gp_admin(p_token);
  if p_to < p_from or p_to - p_from > 400 then raise exception 'Intervallo di date non valido'; end if;
  return json_build_object(
    'today', gp_today(),
    'users', (select coalesce(json_agg(json_build_object('username', username, 'name', name) order by name), '[]') from gp_users
               where role = 'staff' and (coalesce(p_user, '') = '' or username = p_user)),
    'entries', (select coalesce(json_agg(gp_entry_json(e)), '[]') from gp_entries e where e.day between p_from and p_to),
    'calendar', (select coalesce(json_agg(json_build_object('date', day, 'kind', kind, 'desc', descr)), '[]') from gp_calendar where day between p_from and p_to));
end $$;

-- ---------------------------------------------------------------------
-- Permessi: l'app (ruolo anon) può chiamare solo le funzioni pubbliche
-- ---------------------------------------------------------------------
do $$
declare f record; pub text[] := array['gp_login','gp_logout','gp_me','gp_password','gp_users_list','gp_reset_password','gp_entries_get',
  'gp_absence_add','gp_absence_delete','gp_entry_set','gp_entry_delete','gp_calendar_year','gp_calendar_add','gp_calendar_delete',
  'gp_holidays','gp_notifications_get','gp_notifications_read','gp_push','gp_report_data'];
begin
  for f in select p.oid::regprocedure as sig, p.proname from pg_proc p join pg_namespace s on s.oid = p.pronamespace
            where s.nspname = 'public' and p.proname like 'gp\_%' loop
    execute format('revoke all on function %s from public', f.sig);
    if exists (select 1 from pg_roles where rolname = 'anon') then
      execute format('revoke all on function %s from anon, authenticated', f.sig);
      if f.proname = any(pub) then execute format('grant execute on function %s to anon, authenticated', f.sig); end if;
    end if;
  end loop;
end $$;

-- ---------------------------------------------------------------------
-- Dati iniziali
-- ---------------------------------------------------------------------
insert into gp_users (username, name, role, pw_hash)
select u, n, r, extensions.crypt(u, extensions.gen_salt('bf')) from (values
  ('Veronica.Scutari', 'Veronica Scutari', 'admin'),
  ('Gaetano.Scutari',  'Gaetano Scutari',  'admin'),
  ('Rosalia.Riccardi', 'Rosalia Riccardi', 'staff'),
  ('Federica.Cosenza', 'Federica Cosenza', 'staff'),
  ('Lucrezia.Leonetti','Lucrezia Leonetti','staff')) v(u, n, r)
on conflict (username) do nothing;

select gp_add_holidays(extract(year from gp_today())::int), gp_add_holidays(extract(year from gp_today())::int + 1);
