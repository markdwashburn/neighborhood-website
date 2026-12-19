# Run the site

For whoever starts the site and looks after it. You need Docker with Docker Compose,
and a copy of this project's code. Every command runs from the project folder.

## Start and stop the site

```sh
docker compose up -d --build
```

The site is at http://localhost:8080, and its editor at http://edit.localhost:8080.
Both listen only on your own computer (127.0.0.1), not on your network.

To stop it:

```sh
docker compose down
```

Don't add `-v` to that command on a site whose content you want to keep: it deletes
the `data` and `keys` volumes, and with them the content and the accounts.

## Use a release

To run a tested version, check out the newest release instead of `main` (which can
change at any time). Releases are listed on the repository's Releases page:

```sh
git checkout "$(git describe --tags --abbrev=0)"
```

## Use your own content

The site keeps its content in a database (a single file, in the Docker volume named
`data`, with the images beside it). The first time the site starts, it fills the
database from a content folder: `content.json`, plus the photo it names in an
`images/` folder. The fields are listed in [Content format](content-format.md).

1. Copy `content/` to a folder of your own and change it.
1. Check it, without changing anything:

   ```sh
   CONTENT_DIR=/path/to/my-content docker compose run --rm app check
   ```

1. Start the site with it:

   ```sh
   CONTENT_DIR=/path/to/my-content docker compose up -d --build
   ```

Starting with a content folder works only on the first start. If the site has
already been started, import the folder instead (next section).

Keep the content folder readable by other users (the default for files you create):
the program that builds the pages runs as its own user.

## Replace the site's content from a content folder

After the first start, the database is what counts: changing the content folder
does nothing by itself. Use this for what the editor can't change (the photo, the
site's address, the time zone).

1. Import the folder:

   ```sh
   CONTENT_DIR=/path/to/my-content docker compose run --rm app import
   ```

1. Build the pages again:

   ```sh
   docker compose run --rm app render
   ```

The import replaces all the content, or none of it if the folder has a problem. It
replaces text changed in the editor too, and drops every draft. The database keeps
the earlier content as history.

## Get the content out as a content folder

```sh
docker compose run --rm -T app export > my-content.tar
```

The archive holds `content.json` and `images/`.

## Add an admin

Nobody can sign up by themselves. Once there's an admin, they invite everyone else
in the editor: see [Edit the site](edit-the-site.md#invite-someone-admins). For the
first admin, with the site running:

```sh
docker compose run --rm app create-admin -email sam@example.org -name "Sam Example"
```

It prints a link that works once, for one hour. Send it to the person; the steps
they follow are in [Edit the site](edit-the-site.md). Running the command again
before they've finished prints a new link and cancels the old one.

## Start someone's sign-in over

Another admin can do this on the People page. If there's no other admin, and an
admin loses both their authenticator and their recovery codes, or forgets their
password:

```sh
docker compose run --rm app create-admin -reset -email sam@example.org
```

This removes their password, authenticator and recovery codes, signs them out
everywhere, and prints a new link.

## Give the site its own address

Set `EDITOR_URL` to the editor's address, such as
`EDITOR_URL=https://edit.example.org`, wherever you start the site: sign-up links
are made from it, and the editor answers only under that name. The editor must be
served over HTTPS: browsers don't send its sign-in cookie over a plain connection,
except on your own computer.

Behind a proxy (the HTTPS server in front of a real site, for example), the sign-in
limit per address counts the proxy's address for every visitor, so all visitors
share one limit: enough requests from anyone can make the sign-in page answer 429
Too Many Requests for everyone, for as long as they keep coming. This app doesn't yet
have a setting for taking the visitor's address from a proxy.

## Back up the site

The site's content and its editors' accounts exist only in the `data` volume: the
database and the images. Unlike the finished pages, it can't be rebuilt, so back it
up, and keep the backups somewhere other than the computer the site runs on.

To write a backup (a tar archive of the database and the images) while the site is
running:

```sh
docker compose run --rm -T app backup > backup.tar
```

The backup is a consistent copy even if the content changes while it runs. Keep
backups private: the database holds more than the site shows, including earlier
versions of the content, items that were taken off the site, and the editors' names,
email addresses and sign-in records. Passwords and recovery codes are stored only as
hashes, and authenticator secrets only encrypted.

The key that encrypts the authenticator secrets is in its own volume, `keys`, and
isn't in the backup, so that a copy of a backup can't produce sign-in codes. Back the
`keys` volume up separately if you want to move the site to another computer without
anyone setting up their authenticator again. Without the key, people can still sign
in with a recovery code, and an admin's sign-in can be started over.

## Restore a backup

A restore replaces the site's content and accounts with the backup's. It refuses to
run while the editor is running.

1. Stop the editor:

   ```sh
   docker compose stop app
   ```

1. Restore:

   ```sh
   docker compose run --rm -T app restore < backup.tar
   ```

1. Start the editor, which also builds the pages:

   ```sh
   docker compose start app
   ```

The restore checks the backup first (only the files a backup holds, an undamaged
database with the tables this app creates, valid content) and changes nothing if any
check fails. If it's interrupted, run it again with the same backup.

## Read the logs

```sh
docker compose logs
```

This shows three logs:

- **The page builder's:** the site's name, or any problems with the content.
- **The editor's:** one line for each sign-in, failed sign-in, change to the content
  and request refused for lack of permission, naming the person by their number in the database, never by
  password, code or the text they wrote.
- **The web server's:** an access log and an error log. To protect visitors'
  privacy, the access log records only the date and time, the visitor's IP address
  with its last part removed (for example `203.0.113.0`), the page requested without
  any query string, the response status, size and time, the name of the site the
  visitor came from, and the browser's identifier. The error log records refused
  requests (such as a disallowed method) with the full IP address, for spotting
  attacks; requests for missing files appear only in the access log.

Docker keeps at most 3 log files of 10 MB each.

## Find out why the site didn't start

If `docker compose up` says that `app` is unhealthy:

```sh
docker compose logs app
```

It shows what stopped it, such as a problem in the content or in `EDITOR_URL`. A
content problem looks like `content.json: events[2].start: must look like
2027-01-07T19:00`. List items are counted from 0, so `events[2]` is the third event.
If the site was already running, it keeps serving its earlier pages; otherwise it
doesn't start.
