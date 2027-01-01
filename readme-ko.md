[(en-US)](./readme.md) | [(ko-KR)](./readme-ko.md)

# openVectorWiki
[![Go 1.27 이상](https://img.shields.io/badge/go-%3E%3D1.27-blue.svg)](https://go.dev/)
[![라이선스](https://img.shields.io/badge/license-BSD%203--Clause-lightgrey.svg)](./LICENSE)

openVectorWiki는 [openNAMU](https://github.com/openNAMU/openNAMU)를 바탕으로 만든 Go 기반 위키 엔진입니다. Qdrant 기반 벡터/BM25 하이브리드 검색을 지원하며, MCP와 구글 로그인, OpenID Connect(OIDC) 로그인도 쓸 수 있습니다.

## 이 포크에서 바뀐 점

[openNAMU](https://github.com/openNAMU/openNAMU) `beta` 브랜치(v4.24.1.2)를 바탕으로 게임 위키에 필요한 기능을 더했습니다.

### 추가한 기능

구글 로그인, OIDC 로그인, 하이브리드 검색, MCP는 기본으로 꺼져 있으며 `/setting/external`에서 설정합니다.

- **구글 로그인과 가입:** 구글 인증 뒤 닉네임을 정하면 가입됩니다. 이메일은 받지 않습니다. 구글에 등록할 콜백 주소는 `https://<위키 주소>/login/google/callback`입니다.
- **OpenID Connect(OIDC) 로그인과 가입:** Keycloak, Auth0 같은 표준 OIDC 서비스를 연결합니다. 로그인 버튼 이름, 발급자 주소, 클라이언트 ID, 클라이언트 시크릿, 리다이렉트 URI를 입력하세요. 서비스에 등록할 콜백 주소는 `https://<위키 주소>/login/oidc/callback`입니다. 서비스가 디스커버리와 userinfo 주소를 지원해야 합니다. 이메일은 받지 않습니다. 발급자 주소를 바꾸면 이전 주소로 연결한 계정은 이어지지 않습니다.
- **Qdrant 하이브리드 검색:** 본문을 검색할 때 의미(벡터)와 키워드(BM25)로 함께 찾아 결과를 합칩니다. 기본 검색 화면에는 제목이 맞는 문서 다음에 이 결과가 함께 나옵니다. 문서는 요약하지 않고 나눠서 색인합니다. Qdrant 1.17 이상과 OpenAI 호환 임베딩 API가 필요합니다. 제목 검색은 원본과 같습니다.
- **이미지 검색:** 임베딩 모델이 이미지를 받으면 올린 JPEG, PNG, GIF 파일도 색인합니다. 검색 결과에 어울리는 이미지가 함께 나오고, 이미지를 누르면 해당 문서와 유사한 이미지를 볼 수 있습니다.
- **그래프 검색:** 문서와 분류를 노드로 이어 보여 줍니다. 원하는 말을 노드로 넣으면 관련된 문서가 가까운 순서로 크게 모입니다.
- **Cloudflare R2 파일 저장:** 업로드 파일을 DB 대신 R2 버킷에 저장할 수 있습니다. [파일 저장 방식](#파일-저장-방식)을 참고하세요.
- **MCP 서버:** AI 도구가 `/api/mcp`에서 문서를 검색하고 읽고 작성하고 편집하고 삭제하고 이미지를 올릴 수 있습니다. 위키 로그인(OAuth)이나 봇 키로 연결합니다. 사용자별로 분당 60회, 그중 작성과 편집은 10회까지가 기본값입니다. 소유자와 관리자에게는 횟수 제한이 없습니다. 작성과 편집에는 `api_edit` 권한이 필요합니다.
- **새 기본 스킨 `gamewiki`:** PC와 모바일, 밝은 화면과 어두운 화면을 지원합니다. 기본 설정에서 원래 스킨 `ringo`로 바꿀 수 있습니다.

하이브리드 검색을 켜면 열람이 제한된 문서를 포함한 모든 문서 내용과 방문자의 검색어가 임베딩 서버로 전송됩니다. 검색 결과는 열람 권한에 따라 걸러집니다.

### 고친 부분

- **비밀번호:** 새 비밀번호를 bcrypt로 저장합니다. 기존 계정은 다음 로그인 때 자동으로 바뀌며, 바뀐 계정은 원본 openNAMU에서 로그인할 수 없습니다.
- **SQLite:** 요청이 겹칠 때 `database is locked` 오류가 나던 문제를 고쳤습니다.
- **편집기:** Monaco 편집기의 언어 파일을 불러오지 못하던 문제를 고쳤습니다.
- **가입 승인:** 승인할 때 이름 중복을 다시 확인해 기존 계정이 덮어써지지 않게 했습니다.

## 시작하기

v0.1.16 다음 버전부터는 [Docker 이미지](#docker)로만 배포합니다. v0.1.16까지의 바이너리는 [릴리즈 페이지](https://github.com/escon1004/openVectorWiki/releases)에서 받을 수 있고, 그 뒤 버전의 바이너리가 필요하면 소스 폴더에서 `go build`로 만드세요.

| 운영체제 | 바이너리 |
| --- | --- |
| Linux amd64 | main.amd64.bin |
| Linux arm64 | main.arm64.bin |
| Windows amd64 | main.amd64.exe |
| Windows arm64 | main.arm64.exe |
| macOS arm64 | main.mac.arm64.bin |

### Linux

```bash
./main.amd64.bin
```

### Docker

이미지는 `linux/amd64`, `linux/arm64`를 지원합니다. `latest`는 정식 릴리즈에만 갱신되므로 버전을 고정하려면 버전 태그를 사용하세요.

```sh
docker run -d --name openvectorwiki --restart unless-stopped \
  -p 3000:3000 \
  -v openvectorwiki-data:/data \
  ghcr.io/escon1004/openvectorwiki:latest
```

`/data` 볼륨에 DB, `data/set.json`, 업로드 파일 등 실행 중 생성되는 데이터가 저장됩니다. 새 이미지로 컨테이너를 교체할 때도 이 볼륨을 유지하세요. 이미지는 UID/GID `10001`로 실행됩니다. Docker named volume은 바로 사용할 수 있지만, 호스트 디렉터리를 bind mount할 때는 해당 UID가 쓸 수 있어야 합니다. 컨테이너에서는 자체 바이너리 업데이트 대신 새 이미지를 받아 교체하세요.

#### Qdrant와 함께 실행

[docker-compose.yml](./docker-compose.yml)로 위키와 하이브리드 검색용 Qdrant를 함께 실행할 수 있습니다.

```sh
curl -O https://raw.githubusercontent.com/escon1004/openVectorWiki/beta/docker-compose.yml
docker compose up -d
```

`http://localhost:3000`을 열어 먼저 가입하세요. 첫 가입자가 소유자가 됩니다. 그다음 `/setting/external`에서 Qdrant 검색을 켜고 Qdrant 주소에 `http://qdrant:6333`을, 임베딩 API의 주소와 모델, 키를 입력하세요. Qdrant는 위키에서만 접속할 수 있고 호스트에는 포트를 열지 않습니다.

업데이트하려면 `docker compose pull`을 실행한 뒤 `docker compose up -d`를 실행하세요. `docker compose down -v`는 위키 데이터를 모두 지웁니다.

#### 애드온

애드온은 위키와 따로 실행하는 컨테이너에서 돌아갑니다. 위 `docker-compose.yml`과 같은 폴더의 `.env`에 `ADDON_KEY=<길고 무작위인 값>`을 넣고 실행하세요.

```sh
docker compose --profile addon up -d
```

소유자가 `/setting/addon`에서 애드온의 Git 주소를 넣으면 설치됩니다. 업데이트, 재시작, 설정, 끄기, 삭제도 같은 화면에서 합니다. 애드온은 위키 로그인 정보를 받지 않지만 컨테이너 안에서 코드를 실행하므로 믿을 수 있는 애드온만 설치하세요.

애드온 저장소의 맨 위에는 `addon.json`이 있어야 합니다. [openVectorWiki-steam](https://github.com/escon1004/openVectorWiki-steam)을 참고하세요.

### Alpine Linux

정제된 Linux 바이너리는 glibc 호환 런타임 라이브러리가 필요합니다. Alpine Linux는 musl libc를 사용하므로 추가 호환 패키지가 필요합니다.

SQLite는:

```sh
apk add --no-cache gcompat
```

Turso는:

```sh
apk add --no-cache gcompat libgcc
```

필요한 패키지를 설치한 후 표준 Linux 바이너리를 보통 그대로 실행하면 됩니다.

이 지침은 Alpine Linux 3.19(amd64)에서 확인되었습니다. 다른 Alpine 버전과 arm64는 아직 확인되지 않았습니다.

### Windows

```powershell
.\main.amd64.exe
```

기본 포트는 `3000`이며, 실행 시 첫 번째 인자로 변경할 수 있습니다.

```bash
./main.amd64.bin 3000
```

외부에서 접근하지 않고 같은 컴퓨터에서만 사용할 때는 `--localhost`를 추가합니다.

```bash
./main.amd64.bin --localhost
./main.amd64.bin 3000 --localhost
```

서버가 정상적으로 시작되지 않을 때는 이머전시 툴을 실행할 수 있습니다.

```bash
./main.amd64.bin em
```

## 개발자용

소스 코드를 수정하거나 직접 빌드하려는 경우에 참고하세요.

### 클론

아래 명령을 터미널(명령 프롬프트)에 입력하여 본 리포지토리를 클론할 수 있습니다.

- `git clone -b beta https://github.com/escon1004/openVectorWiki.git`

### 빌드 및 테스트

소스에서 빌드하려면 Go 1.27 이상이 필요합니다.

```bash
./linux.sh linux_amd64
```

Windows에서는 다음 명령을 사용할 수 있습니다.

```powershell
.\windows.ps1 windows_amd64
```

직접 빌드하려면 다음 명령을 사용할 수 있습니다.

```bash
go build -o main .
./main
```

변경 사항을 확인할 때는 다음 명령을 사용할 수 있습니다.

```bash
go test ./...
go vet ./...
```

### 스킨 SCSS (선택)

스킨의 CSS 경로와 같은 위치에 `.scss`(또는 `.sass`) 파일이 있고 `.css` 파일이 없으면, 서버 시작 시와 파일/import 변경 시 순수 Go Sass 컴파일러로 CSS를 생성해 제공합니다.

- `@use`/`@import`는 해당 스킨 디렉터리 안에서만 허용됩니다.
- 기존 `.css` 파일이 있으면 `.css`가 우선합니다.
- `.cache_vN` 캐시를 쓰는 스킨은 SCSS를 바꿀 때 버전을 올리세요.
- 바이너리에 내장된 기본 스킨은 컴파일된 CSS를 포함하므로 이 기능의 대상이 아닙니다.

### 릴리즈 게시 (관리자)

`version.json`의 `r_ver`를 고치고 `v0.1.0`처럼 같은 이름의 태그를 올리세요. 워크플로는 테스트를 돌리지 않으므로 태그를 올리기 전에 직접 돌리세요. 워크플로가 멀티아키텍처 이미지를 `ghcr.io/escon1004/openvectorwiki`에 게시합니다. 하이픈이 없는 정식 태그만 `latest`를 갱신합니다.

## 데이터베이스 설정

기본 설정은 `data/set.json`에서 지정합니다.

```json
{"db_type":"sqlite","db":"data"}
```

위 설정에서는 실행 디렉터리의 `data.db`를 SQLite 데이터베이스로 사용합니다. 설정이 없으면 SQLite의 `data.db`를 기본값으로 사용합니다.

MySQL을 사용하려면 `data/set.json`을 다음처럼 작성하고 `data/mysql.json`에 접속 정보를 넣습니다.

```json
{"db_type":"mysql","db":"openNAMU"}
```

```json
{"user":"username","password":"password","host":"127.0.0.1","port":"3306"}
```

PostgreSQL을 사용하려면 `db_type`을 `postgres`로 지정하고 `data/postgres.json`에 접속 정보를 넣습니다. 데이터베이스가 없으면 서버가 시작할 때 생성하므로 계정에 `CREATEDB` 권한이 필요합니다.

```json
{"db_type":"postgres","db":"openNAMU"}
```

```json
{"host":"127.0.0.1","port":"5432","user":"opennamu","password":"password","sslmode":"disable"}
```

PostgreSQL은 `?` 플레이스홀더, `limit ?, ?`, `collate nocase`, `id + 0` 같은 SQLite/MySQL 문법을 서버가 자동으로 변환해 실행합니다. 대소문자 무시 비교에는 비결정적 ICU 콜레이션(`opennamu_ci`)을 사용하므로 PostgreSQL 12 이상이 필요합니다. 자동 백업(`back_up`)은 로컬 파일 DB에서만 동작합니다.

Turso 엔진(로컬 파일)을 사용하려면 `db_type`을 `turso`로 지정합니다. 파일 이름은 SQLite와 같은 방식으로 해석되며, 서버나 네트워크 접속 없이 `data.db`를 Turso 임베디드 드라이버로 엽니다.

```json
{"db_type":"turso","db":"data"}
```

`turso`를 선택하면 MVCC 저널 모드(`journal_mode = mvcc`)가 기본 적용되어 동시 쓰기 충돌이 완화됩니다. 단, MVCC는 아직 실험적 기능이므로 중요한 위키 데이터는 정기적으로 백업하세요. 자동 백업(`back_up`)은 SQLite와 Turso 모두 지원하며, 백업 파일은 Turso 드라이버로만 열 수 있습니다. 제약 사항은 다음과 같습니다.

- Turso로 데이터를 쓴 뒤 `db_type`을 `sqlite`로 되돌리려면 먼저 체크포인트를 실행해야 변경 사항이 보입니다.
- 서버 실행 중 데이터베이스 파일을 sqlite3 CLI 등 다른 프로세스로 열지 마세요.
- windows/arm64 바이너리에서는 turso를 선택할 수 없습니다(기본 제공 라이브러리 미제공).

기존 데이터베이스를 전환하기 전에는 반드시 데이터베이스와 설정 파일을 백업하세요.

## 파일 저장 방식

업로드 파일은 `데이터베이스`, `로컬 디스크`, `Cloudflare R2`에 저장할 수 있으며, 관리자 설정의 `파일 저장 방식`에서 선택합니다.

- 신규 설치는 `데이터베이스`가 기본입니다. 기존 설치는 설정을 바꾸지 않는 한 `로컬 디스크`를 그대로 사용합니다.
- 저장 방식을 바꿔도 기존 파일은 자동으로 이전되지 않습니다. 다만 이전 방식으로 저장된 파일도 계속 읽을 수 있습니다.
- 데이터베이스 저장은 base64 인코딩으로 약 33% 크기가 늘어나 데이터베이스와 백업 파일이 커집니다. SQLite/Turso 자동 백업(`back_up`)을 켜면 업로드 파일도 함께 백업됩니다.
- 대용량 영상처럼 파일 크기가 큰 위키는 `로컬 디스크`나 `Cloudflare R2`가 적합합니다.
- R2를 쓰려면 버킷과 그 버킷의 객체 읽기 및 쓰기 권한이 있는 R2 API 토큰을 만든 뒤, `파일 저장 방식` 아래에 S3 API 주소, 버킷 이름, 액세스 키 ID, 비밀 액세스 키를 입력하세요. 버킷은 공개하지 않아도 됩니다. 위키가 열람 권한을 확인한 뒤 파일을 읽어 보여 줍니다.
- 저장 방식과 R2 값은 환경 변수로도 정할 수 있습니다: `NAMU_FILE_STORAGE`(`local`, `db`, `r2`), `NAMU_R2_ENDPOINT`, `NAMU_R2_BUCKET`, `NAMU_R2_ACCESS_KEY_ID`, `NAMU_R2_SECRET_ACCESS_KEY`. 환경 변수는 관리자 설정보다 우선하며 데이터베이스에 저장하지 않습니다.
- 데이터베이스에 있는 파일을 R2로 옮기려면 저장 방식을 R2로 정한 뒤 `openNAMU em file_to_r2`를 실행하세요(Docker: `docker exec openvectorwiki openNAMU em file_to_r2`). 옮기는 동안에도 위키를 쓸 수 있고, R2에 올린 파일을 확인한 뒤에만 데이터베이스의 내용을 바꿉니다. 다시 실행하면 남은 파일부터 이어서 옮깁니다. 먼저 데이터베이스를 백업하세요.
- 자동 백업에는 R2에 저장한 파일이 들어가지 않습니다. DB에는 파일 위치만 남으므로 버킷과 DB를 모두 보관하세요.

## 현재 상태

오픈나무는 현재 beta 단계입니다.

- Go 단일 서버로 실행합니다.
- SQLite, MySQL, Turso(임베디드)를 지원합니다.
- 기본 스킨과 언어 데이터는 바이너리에 포함됩니다.

## 역방향 프록시 / IP 식별

오픈나무는 **IP를 가져올 헤더** 설정에 따라 직접 TCP 연결 또는 전달 헤더에서
클라이언트 주소를 가져옵니다. **신뢰할 프록시** 필드는 쉼표나 줄바꿈으로 구분한
IP 주소/CIDR 네트워크이며, 직접 연결 대시(접속 원)가 여기 포함된 경우에만
`X-Real-IP` 또는 `CF-Connecting-IP` 헤더가 적용됩니다. 프록시/리버스 프록시
주소를 기재하십시오(클라이언트 주소가 아닙니다). 공백이면 신뢰할 프록시가
없어 직접 연결 주소가 사용됩니다. `0.0.0.0/0` / `::/0`은 거부됩니다.

- **nginx**: nginx 주소를 *신뢰할 프록시*에 추가하고 *IP를 가져올 헤더*를
  `HTTP_X_REAL_IP`로 설정하세요(`proxy_set_header X-Real-IP $remote_addr;`.
  신뢰할 프록시가 없으면 오픈나무는 nginx 주소를 봅니다).
- **Apache**: Apache 주소를 *신뢰할 프록시*에 추가하고 *IP를 가져올 헤더*를
  `HTTP_X_REAL_IP`로 설정하세요. 가상 호스트에 `ProxyPreserveHost On`,
  `RequestHeader set X-Real-IP "%{REMOTE_ADDR}s"`,
  `ProxyPass / http://127.0.0.1:3000/`,
  `ProxyPassReverse / http://127.0.0.1:3000/`를 추가합니다(`mod_proxy`,
  `mod_proxy_http`, `mod_headers` 필요). Apache와 오픈나무가 같은 서버라면
  신뢰할 프록시는 `127.0.0.1`(IPv6는 `::1`)입니다.
- **Cloudflare**: *IP를 가져올 헤더*를 `HTTP_CF_CONNECTING_IP`로 설정하고
  Cloudflare 엿지 IP 구간을 *신뢰할 프록시*에 추가하십시오.
- **Python WSGI (`app.py`)**: 브리지는 클라이언트가 보낸 IP 전달 헤더를
  검증된 WSGI `REMOTE_ADDR`로 대체합니다. WSGI 앞에 역방향 프록시가 있다면
  직접 연결 프록시를 검증한 뒤에만 WSGI 서버/프록시 미들웨어가 클라이언트 IP를
  `REMOTE_ADDR`에 설정하도록 구성하십시오. 그렇지 않으면 오픈나무는 WSGI 피어
  주소를 사용합니다. Go 백엔드에서는 WSGI-to-Go 피어(일반적으로 `127.0.0.1`)만
  *신뢰할 프록시*에 추가하고 전달 헤더 모드를 사용해야 해당 주소가 적용됩니다.
  이 설정이 없으면 Go는 전달 헤더를 무시하고 피어 주소를 사용자 식별자로 사용하므로
  전체 루프백 대역을 신뢰하거나 브리지 주소에 높은 IP 권한을 부여하지 마십시오.

설정을 변경한 뒤 오픈나무를 재시작하십시오.

## 기여

오픈나무에는 확인되지 않은 버그가 존재할 수 있습니다. 이를 보고해주시면 오픈나무의 발전을 도울 수 있습니다. [여기](https://github.com/openNAMU/openNAMU/issues/new)를 눌러 버그를 보고해주세요.

오픈나무는 오픈소스 프로젝트입니다. 원한다면 직접 코드를 수정하고 [Pull Request](https://github.com/openNAMU/openNAMU/compare)를 보낼 수 있습니다.

## 라이선스

오픈나무 프로젝트는 [BSD 3-Clause License](./LICENSE)를 따릅니다. 자세한 내용은 문서를 참고하세요.

### 포함된 외부 프로젝트

- [Quotes icon - Dave Gandy](http://www.flaticon.com/free-icon/quote-left_25672)
- [highlight.js](https://highlightjs.org/)
- [KaTeX](https://katex.org/)
- [Feather](https://feathericons.com/)
- [go.mod](./go.mod)

### 도움을 주신 분들

- [Team Croatia](https://github.com/TeamCroatia)
- Basix
- Efrit
- 기타 여러 사람들

## 지원 문법

- 나무마크 (NamuMark)
- 마크다운 (Markdown)
- MacroMark
- Raw

## 기타

- 첫 가입자에게 소유자 권한이 부여됩니다.
- 기본 포트는 `3000`입니다.
- [기여자 목록](https://github.com/openNAMU/openNAMU/graphs/contributors)
- [예전 히스토리 1](https://github.com/openNAMU/openNAMU-Backup)
