import type {
  ApiPopAlbum,
  ApiPopArtist,
  ApiPopTodayResponse,
  MobileTrackLyricsDTO,
  ClassicalComposerWorksResponse,
  ClassicalComposersResponse,
  ClassicalPerformerDetailResponse,
  ClassicalPerformersResponse,
  ClassicalUncataloguedResponse,
  ClassicalWorkDetailResponse,
  ClassicalWorksResponse,
  DataSourceMode,
  IntakeCommitResponse,
  IntakePreviewResponse,
  IntakePullCommitResponse,
  IntakePullPreviewResponse,
  IntakeSearchResponse,
  SearchHitDTO,
  SearchResponseDTO,
} from "./types";

async function fetchJSON<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init);
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    try {
      const errBody = await res.json();
      if (errBody?.error?.message) msg = errBody.error.message;
    } catch {
      // ignore non-JSON body
    }
    throw new Error(msg);
  }
  return (await res.json()) as T;
}

// ── Synthetic Demo Fallback (when backend is offline / synthetic mode) ───────

const SYNTHETIC_POP_ALBUMS: ApiPopAlbum[] = [
  {
    id: "syn-pop-1",
    work_id: "syn-pop-1",
    title: "恋人へ",
    primary_artist_id: "syn-art-lamp",
    artist_display: "Lamp",
    release_type: "studio",
    first_release_year: 2004,
    first_release_date: "2004-02-11",
    vinyl_available: true,
    studio_catalog_order: 2,
    dominant_rgb: "#3D6A9E",
    archive: {
      tier: "editorial",
      credits: [
        { role: "制作 / 编曲", value: "染谷大阳 · 永井祐介 · 榊原香保里" },
        { role: "母带", value: "Botanical House" },
      ],
      liner_notes: "涩谷系与巴西波萨诺瓦交汇的冬日抒情小品，2004 年初版于东京独立厂牌发行。",
      release_status: "confirmed",
    },
    last_viewed_at: "2026-12-28T14:20:00Z",
    view_count: 14,
    copy_count: 2,
    release_count: 2,
    releases: [
      {
        release: {
          id: "syn-rel-lamp-cd",
          title: "恋人へ",
          label: "Motel Bleu",
          catalog_number: "MBRC-005",
          barcode: "4526180005124",
          release_year: 2004,
          year_precision: "exact",
          release_date_text: "2004-02-11",
          country: "JP",
          format: "CD",
          status: "confirmed",
          notes: "日版初版带侧标",
          artist_display: "Lamp",
          artists: [{ artist_id: "syn-art-lamp", position: 1, role: "main", credited_name: "Lamp", display_name: "Lamp" }],
          version: 1,
          created_at: "2026-01-01T00:00:00Z",
          updated_at: "2026-01-01T00:00:00Z",
        },
        copies: [
          {
            item: {
              id: "syn-item-lamp-1",
              release_id: "syn-rel-lamp-cd",
              kind: "physical",
              status: "active",
              condition: "NM / NM",
              shelf_location: "A2-08",
              acquired_on: "2025-10-12",
              notes: "带完整 OBI 侧标与歌词本",
              version: 1,
              created_at: "2025-10-12T00:00:00Z",
              updated_at: "2025-10-12T00:00:00Z",
            },
            release: {
              id: "syn-rel-lamp-cd",
              title: "恋人へ",
              label: "Motel Bleu",
              catalog_number: "MBRC-005",
              barcode: "4526180005124",
              release_year: 2004,
              year_precision: "exact",
              release_date_text: "2004-02-11",
              country: "JP",
              format: "CD",
              status: "confirmed",
              notes: "",
              artist_display: "Lamp",
              artists: [],
              version: 1,
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
            duplicate_count: 1,
            duplicate_index: 1,
            asset_status: {
              digitization_status: "archived",
              backup_status: "verified_backed_up",
              consistency_verified: true,
              storage_independence: "distinct_device_unconfirmed",
              last_verified_at: "2026-12-01T00:00:00Z",
              playable: true,
              copy_count: 1,
              file_set_count: 2,
              distinct_locations: 2,
              verified_locations: 2,
              file_sets: [],
            },
          },
        ],
        tracks: [
          { disc_number: 1, track_number: 1, title: "恋人へ", duration: "4:12", has_lyrics: true },
          { disc_number: 1, track_number: 2, title: "ひろがるなみだ", duration: "3:58", has_lyrics: false },
          { disc_number: 1, track_number: 3, title: "最終列車は25時", duration: "4:45", has_lyrics: false },
          { disc_number: 1, track_number: 4, title: "日曜日のお別れ", duration: "4:06", has_lyrics: false },
          { disc_number: 1, track_number: 5, title: "明日になれば僕は", duration: "5:02", has_lyrics: false },
        ],
        archive: { tier: "editorial", credits: [], liner_notes: "", release_status: "confirmed" },
        repertoire: "popular",
        dominant_rgb: "#3D6A9E",
      },
    ],
  },
  {
    id: "syn-pop-2",
    work_id: "syn-pop-2",
    title: "OK Computer",
    primary_artist_id: "syn-art-radiohead",
    artist_display: "Radiohead",
    release_type: "studio",
    first_release_year: 1997,
    first_release_date: "1997-05-21",
    vinyl_available: true,
    studio_catalog_order: 3,
    dominant_rgb: "#4A647B",
    archive: {
      tier: "editorial",
      credits: [{ role: "制作", value: "Nigel Godrich · Radiohead" }],
      liner_notes: "九十年代末最具影响力的另类摇滚概念专辑，英版初版 2LP 折页封套。",
      release_status: "confirmed",
    },
    last_viewed_at: "2026-11-15T10:00:00Z",
    view_count: 9,
    copy_count: 1,
    release_count: 1,
    releases: [
      {
        release: {
          id: "syn-rel-okc-lp",
          title: "OK Computer",
          label: "Parlophone",
          catalog_number: "NODATA 02",
          barcode: "724385522918",
          release_year: 1997,
          year_precision: "exact",
          release_date_text: "1997-05-21",
          country: "UK",
          format: "2LP",
          status: "confirmed",
          notes: "UK First Pressing",
          artist_display: "Radiohead",
          artists: [{ artist_id: "syn-art-radiohead", position: 1, role: "main", credited_name: "Radiohead", display_name: "Radiohead" }],
          version: 1,
          created_at: "2026-01-01T00:00:00Z",
          updated_at: "2026-01-01T00:00:00Z",
        },
        copies: [
          {
            item: {
              id: "syn-item-okc-1",
              release_id: "syn-rel-okc-lp",
              kind: "physical",
              status: "active",
              condition: "NM / NM",
              shelf_location: "A1-04",
              acquired_on: "2026-11-12",
              notes: "UK 初版折页封套",
              version: 1,
              created_at: "2026-11-12T00:00:00Z",
              updated_at: "2026-11-12T00:00:00Z",
            },
            release: {
              id: "syn-rel-okc-lp",
              title: "OK Computer",
              label: "Parlophone",
              catalog_number: "NODATA 02",
              barcode: "724385522918",
              release_year: 1997,
              year_precision: "exact",
              release_date_text: "1997-05-21",
              country: "UK",
              format: "2LP",
              status: "confirmed",
              notes: "",
              artist_display: "Radiohead",
              artists: [],
              version: 1,
              created_at: "2026-01-01T00:00:00Z",
              updated_at: "2026-01-01T00:00:00Z",
            },
            duplicate_count: 1,
            duplicate_index: 1,
            asset_status: {
              digitization_status: "not_recorded",
              backup_status: "no_files",
              consistency_verified: false,
              storage_independence: "unknown",
              last_verified_at: null,
              playable: false,
              copy_count: 0,
              file_set_count: 0,
              distinct_locations: 0,
              verified_locations: 0,
              file_sets: [],
            },
          },
        ],
        tracks: [
          { disc_number: 1, track_number: 1, title: "Airbag", duration: "4:44", has_lyrics: false },
          { disc_number: 1, track_number: 2, title: "Paranoid Android", duration: "6:23", has_lyrics: false },
          { disc_number: 1, track_number: 3, title: "Subterranean Homesick Alien", duration: "4:27", has_lyrics: false },
          { disc_number: 1, track_number: 4, title: "Exit Music (For a Film)", duration: "4:24", has_lyrics: false },
          { disc_number: 1, track_number: 5, title: "Let Down", duration: "4:59", has_lyrics: false },
        ],
        archive: { tier: "editorial", credits: [], liner_notes: "", release_status: "confirmed" },
        repertoire: "popular",
        dominant_rgb: "#4A647B",
      },
    ],
  },
  {
    id: "syn-pop-3",
    work_id: "syn-pop-3",
    title: "For You",
    primary_artist_id: "syn-art-tatsuro",
    artist_display: "山下達郎",
    release_type: "studio",
    first_release_year: 1982,
    first_release_date: "1982-01-21",
    vinyl_available: true,
    studio_catalog_order: 6,
    dominant_rgb: "#B6733F",
    archive: {
      tier: "credits",
      credits: [{ role: "封面插画", value: "鈴木英人" }],
      liner_notes: "City Pop 黄金时代的代表作，AIR Records 日版初版黑胶。",
      release_status: "confirmed",
    },
    last_viewed_at: null,
    view_count: 5,
    copy_count: 1,
    release_count: 1,
    releases: [
      {
        release: {
          id: "syn-rel-foryou-lp",
          title: "For You",
          label: "AIR Records",
          catalog_number: "RAL-8801",
          barcode: "",
          release_year: 1982,
          year_precision: "exact",
          release_date_text: "1982-01-21",
          country: "JP",
          format: "LP",
          status: "confirmed",
          notes: "日版初版无条码",
          artist_display: "山下達郎",
          artists: [{ artist_id: "syn-art-tatsuro", position: 1, role: "main", credited_name: "山下達郎", display_name: "山下達郎" }],
          version: 1,
          created_at: "2026-01-01T00:00:00Z",
          updated_at: "2026-01-01T00:00:00Z",
        },
        copies: [],
        tracks: [
          { disc_number: 1, track_number: 1, title: "Sparkle", duration: "4:13", has_lyrics: false },
          { disc_number: 1, track_number: 2, title: "Music Book", duration: "5:08", has_lyrics: false },
          { disc_number: 1, track_number: 3, title: "Morning Glory", duration: "3:28", has_lyrics: false },
          { disc_number: 1, track_number: 4, title: "Futari", duration: "5:46", has_lyrics: false },
        ],
        archive: { tier: "credits", credits: [], liner_notes: "", release_status: "confirmed" },
        repertoire: "popular",
        dominant_rgb: "#B6733F",
      },
    ],
  },
  {
    id: "syn-pop-4",
    work_id: "syn-pop-4",
    title: "In Aller Stille",
    primary_artist_id: "syn-art-dth",
    artist_display: "Die Toten Hosen",
    release_type: "studio",
    first_release_year: 2008,
    first_release_date: "2008-11-14",
    vinyl_available: true,
    studio_catalog_order: 13,
    dominant_rgb: "230,194,41",
    archive: {
      tier: "credits",
      credits: [{ role: "制作", value: "Vincent Sorg" }],
      liner_notes: "德国杜塞尔多夫乐队第十三张录音室专辑，黑底黄字极简封套。",
      release_status: "confirmed",
    },
    last_viewed_at: "2027-01-01T10:00:00Z",
    view_count: 3,
    copy_count: 1,
    release_count: 1,
    releases: [
      {
        release: {
          id: "syn-rel-dth-ias",
          title: "In Aller Stille",
          label: "JKP",
          catalog_number: "52450-108",
          barcode: "4047179184820",
          release_year: 2008,
          year_precision: "exact",
          release_date_text: "2008-11-14",
          country: "DE",
          format: "CD",
          status: "confirmed",
          notes: "德版首版 CD",
          artist_display: "Die Toten Hosen",
          artists: [{ artist_id: "syn-art-dth", position: 1, role: "main", credited_name: "Die Toten Hosen", display_name: "Die Toten Hosen" }],
          version: 1,
          created_at: "2027-01-01T00:00:00Z",
          updated_at: "2027-01-01T00:00:00Z",
        },
        copies: [
          {
            item: {
              id: "syn-item-dth-1",
              release_id: "syn-rel-dth-ias",
              kind: "physical",
              status: "active",
              condition: "NM / NM",
              shelf_location: "B3-02",
              acquired_on: "2027-01-01",
              notes: "待 XLD 抓轨",
              version: 1,
              created_at: "2027-01-01T00:00:00Z",
              updated_at: "2027-01-01T00:00:00Z",
            },
            release: {
              id: "syn-rel-dth-ias",
              title: "In Aller Stille",
              label: "JKP",
              catalog_number: "52450-108",
              barcode: "4047179184820",
              release_year: 2008,
              year_precision: "exact",
              release_date_text: "2008-11-14",
              country: "DE",
              format: "CD",
              status: "confirmed",
              notes: "",
              artist_display: "Die Toten Hosen",
              artists: [],
              version: 1,
              created_at: "2027-01-01T00:00:00Z",
              updated_at: "2027-01-01T00:00:00Z",
            },
            duplicate_count: 1,
            duplicate_index: 1,
            asset_status: {
              digitization_status: "not_recorded",
              backup_status: "no_files",
              consistency_verified: false,
              storage_independence: "unknown",
              last_verified_at: null,
              playable: false,
              copy_count: 0,
              file_set_count: 0,
              distinct_locations: 0,
              verified_locations: 0,
              file_sets: [],
            },
          },
        ],
        tracks: [
          { disc_number: 1, track_number: 1, title: "Strom", duration: "2:49", has_lyrics: false },
          { disc_number: 1, track_number: 2, title: "Innen alles neu", duration: "2:57", has_lyrics: false },
          { disc_number: 1, track_number: 3, title: "Disco", duration: "3:22", has_lyrics: false },
        ],
        archive: { tier: "credits", credits: [], liner_notes: "", release_status: "confirmed" },
        repertoire: "popular",
        dominant_rgb: "230,194,41",
      },
    ],
  },
];

const SYNTHETIC_POP_ARTISTS: ApiPopArtist[] = [
  {
    artist_id: "syn-art-lamp",
    canonical_name: "Lamp",
    display_name: "Lamp",
    bio_short: "2000 年结成于东京的三人独立乐队，以精致的和声与巴西律动著称。",
    studio_total_override: 7,
    studio_total_source: "musicbrainz",
    badges: {
      studio_owned: 1,
      studio_total: 7,
      studio_complete: false,
      vinyl_owned: 0,
      vinyl_total: 4,
      vinyl_complete: false,
      lossless_verified_count: 1,
      lossless_verified: true,
    },
    celebrated_studio_at: null,
    celebrated_vinyl_at: null,
    celebrated_lossless_at: null,
    wishlist: [
      { id: "syn-wish-1", artist_id: "syn-art-lamp", work_title: "ゆめ", release_year: 2014, release_type: "studio", note: "优先寻找日版黑胶再版" },
    ],
    missing_studio_albums: [
      { title: "東京ユウトピア通信", first_release_year: 2011, mbid: "11111111-1111-4111-8111-111111111101" },
      { title: "彼女の時計", first_release_year: 2018, mbid: "11111111-1111-4111-8111-111111111102" },
    ],
    works: [
      { work_id: "syn-pop-1", title: "恋人へ", release_type: "studio", first_release_year: 2004, vinyl_available: true, studio_catalog_order: 2, owned: true, has_vinyl_copy: false, lossless_verified: true, dominant_rgb: "#3D6A9E" },
    ],
  },
  {
    artist_id: "syn-art-radiohead",
    canonical_name: "Radiohead",
    display_name: "Radiohead",
    bio_short: "英国牛津摇滚乐队，九十年代至新世纪最具实验精神的摇滚代表之一。",
    studio_total_override: 9,
    studio_total_source: "musicbrainz",
    badges: {
      studio_owned: 1,
      studio_total: 9,
      studio_complete: false,
      vinyl_owned: 1,
      vinyl_total: 9,
      vinyl_complete: false,
      lossless_verified_count: 0,
      lossless_verified: false,
    },
    celebrated_studio_at: null,
    celebrated_vinyl_at: null,
    celebrated_lossless_at: null,
    wishlist: [],
    missing_studio_albums: [
      { title: "Kid A", first_release_year: 2000, mbid: "22222222-2222-4222-8222-222222222201" },
      { title: "In Rainbows", first_release_year: 2007, mbid: "22222222-2222-4222-8222-222222222202" },
      { title: "A Moon Shaped Pool", first_release_year: 2016, mbid: "22222222-2222-4222-8222-222222222203" },
    ],
    works: [
      { work_id: "syn-pop-2", title: "OK Computer", release_type: "studio", first_release_year: 1997, vinyl_available: true, studio_catalog_order: 3, owned: true, has_vinyl_copy: true, lossless_verified: false, dominant_rgb: "#4A647B" },
    ],
  },
  {
    artist_id: "syn-art-tatsuro",
    canonical_name: "Tatsuro Yamashita",
    display_name: "山下達郎",
    bio_short: "日本创作歌手、编曲家与制作人，City Pop 美学的核心奠基者。",
    studio_total_override: 14,
    studio_total_source: "manual",
    badges: {
      studio_owned: 1,
      studio_total: 14,
      studio_complete: false,
      vinyl_owned: 1,
      vinyl_total: 12,
      vinyl_complete: false,
      lossless_verified_count: 0,
      lossless_verified: false,
    },
    celebrated_studio_at: null,
    celebrated_vinyl_at: null,
    celebrated_lossless_at: null,
    wishlist: [],
    missing_studio_albums: [],
    works: [
      { work_id: "syn-pop-3", title: "For You", release_type: "studio", first_release_year: 1982, vinyl_available: true, studio_catalog_order: 6, owned: true, has_vinyl_copy: true, lossless_verified: false, dominant_rgb: "#B6733F" },
    ],
  },
  {
    artist_id: "syn-art-dth",
    canonical_name: "Die Toten Hosen",
    display_name: "Die Toten Hosen",
    hero_image_url: "",
    bio_short: "德国最具代表性的朋克摇滚乐队之一，1982 年成立于杜塞尔多夫，兼具直白旋律与社会观察。",
    studio_total_override: 17,
    studio_total_source: "musicbrainz",
    badges: {
      studio_owned: 1,
      studio_total: 17,
      studio_complete: false,
      vinyl_owned: 0,
      vinyl_total: 10,
      vinyl_complete: false,
      lossless_verified_count: 0,
      lossless_verified: false,
    },
    celebrated_studio_at: null,
    celebrated_vinyl_at: null,
    celebrated_lossless_at: null,
    wishlist: [
      {
        id: "syn-wish-dth-1",
        artist_id: "syn-art-dth",
        work_title: "Ballast der Republik",
        release_year: 2012,
        release_type: "studio",
        external_mbid: "44444444-4444-4444-8444-444444444402",
        note: "",
      },
    ],
    missing_studio_albums: [
      { title: "Laune der Natur", first_release_year: 2017, mbid: "44444444-4444-4444-8444-444444444401" },
      { title: "Zurück zum Glück", first_release_year: 2004, mbid: "44444444-4444-4444-8444-444444444403" },
      { title: "Auswärtsspiel", first_release_year: 2002, mbid: "44444444-4444-4444-8444-444444444404" },
      { title: "Unsterblich", first_release_year: 1999, mbid: "44444444-4444-4444-8444-444444444405" },
      { title: "Opium fürs Volk", first_release_year: 1996, mbid: "44444444-4444-4444-8444-444444444406" },
    ],
    works: [
      { work_id: "syn-pop-4", title: "In Aller Stille", release_type: "studio", first_release_year: 2008, vinyl_available: true, studio_catalog_order: 13, owned: true, has_vinyl_copy: false, lossless_verified: false, dominant_rgb: "230,194,41" },
    ],
  },
];

const SYNTHETIC_CLASSICAL_WORKS: ClassicalWorksResponse = {
  total: 2,
  works: [
    {
      work_id: "syn-cl-bwv988",
      composer_artist_id: "syn-cl-bach",
      composer_display_name: "巴赫",
      composer_canonical_name: "Johann Sebastian Bach",
      era: "baroque",
      title: "哥德堡变奏曲",
      original_title: "Goldberg-Variationen, BWV 988",
      nickname: null,
      catalogue_system: "BWV",
      catalogue_number: "988",
      work_form: "keyboard",
      key_signature: "G 大调",
      composition_year_text: "1741",
      recording_count: 2,
      has_live: false,
      has_excerpt_only: false,
      cover_url: null,
      representative_recording: {
        recording_id: "syn-rec-gould-1955",
        performers: [{ role: "soloist", name: "Glenn Gould", artist_id: "syn-perf-gould" }],
        recording_year_start: 1955,
        recording_date_text: "1955-06",
        label: "Columbia Masterworks",
        is_live: false,
      },
    },
    {
      work_id: "syn-cl-op125",
      composer_artist_id: "syn-cl-beethoven",
      composer_display_name: "贝多芬",
      composer_canonical_name: "Ludwig van Beethoven",
      era: "classical",
      title: "第九交响曲「合唱」",
      original_title: "Sinfonie Nr. 9 d-Moll op. 125",
      nickname: "合唱",
      catalogue_system: "Op.",
      catalogue_number: "125",
      work_form: "symphony",
      key_signature: "d 小调",
      composition_year_text: "1824",
      recording_count: 1,
      has_live: true,
      has_excerpt_only: false,
      cover_url: null,
      representative_recording: {
        recording_id: "syn-rec-furtwangler-1951",
        performers: [{ role: "conductor", name: "Wilhelm Furtwängler", artist_id: "syn-perf-furt" }],
        recording_year_start: 1951,
        recording_date_text: "1951-07-29",
        label: "EMI Classics",
        is_live: true,
      },
    },
  ],
};

const SYNTHETIC_CLASSICAL_COMPOSERS: ClassicalComposersResponse = {
  summary: { composer_count: 2, work_count: 2, recording_count: 3 },
  curation_works: [
    {
      work_id: "syn-cl-bwv988",
      composer_artist_id: "syn-cl-bach",
      composer_display_name: "巴赫",
      title: "哥德堡变奏曲",
      nickname: null,
      catalogue_system: "BWV",
      catalogue_number: "988",
      recording_count: 2,
    },
  ],
  composers: [
    {
      artist_id: "syn-cl-bach",
      canonical_name: "Johann Sebastian Bach",
      display_name: "巴赫",
      era: "baroque",
      birth_year: 1685,
      death_year: 1750,
      work_count: 1,
      recording_count: 2,
      hero_image_url: null,
    },
    {
      artist_id: "syn-cl-beethoven",
      canonical_name: "Ludwig van Beethoven",
      display_name: "贝多芬",
      era: "classical",
      birth_year: 1770,
      death_year: 1827,
      work_count: 1,
      recording_count: 1,
      hero_image_url: null,
    },
  ],
  uncatalogued_releases: [
    {
      release_id: "syn-cl-uncat-1",
      title: "Mahler: Symphony No. 5",
      artist_display: "Leonard Bernstein · Wiener Philharmoniker",
      label: "Deutsche Grammophon",
      catalog_number: "423 608-2",
      format: "CD",
      release_year: 1988,
      cover_url: null,
      copy_count: 1,
      has_digital: false,
      added_at: "2027-01-01T12:00:00Z",
    },
  ],
};

const SYNTHETIC_CLASSICAL_PERFORMERS: ClassicalPerformersResponse = {
  total: 2,
  performers: [
    {
      performer_key: "syn-perf-gould",
      artist_id: "syn-perf-gould",
      name: "Glenn Gould",
      roles: ["soloist"],
      recording_count: 2,
      work_count: 1,
      release_count: 3,
      box_set_count: 1,
      hero_image_url: null,
    },
    {
      performer_key: "syn-perf-furt",
      artist_id: "syn-perf-furt",
      name: "Wilhelm Furtwängler",
      roles: ["conductor"],
      recording_count: 1,
      work_count: 1,
      release_count: 1,
      box_set_count: 0,
      hero_image_url: null,
    },
  ],
};

const SYNTHETIC_WORK_DETAILS: Record<string, ClassicalWorkDetailResponse> = {
  "syn-cl-bwv988": {
    work: {
      work_id: "syn-cl-bwv988",
      composer_artist_id: "syn-cl-bach",
      composer_display_name: "巴赫",
      composer_canonical_name: "Johann Sebastian Bach",
      title: "哥德堡变奏曲",
      original_title: "Goldberg-Variationen, BWV 988",
      nickname: null,
      catalogue_system: "BWV",
      catalogue_number: "988",
      work_form: "keyboard",
      key_signature: "G 大调",
      composition_year_text: "1741",
    },
    recordings: [
      {
        recording_id: "syn-rec-gould-1955",
        performers: [{ role: "soloist", name: "Glenn Gould", artist_id: "syn-perf-gould" }],
        recording_year_start: 1955,
        recording_year_end: 1955,
        recording_date_text: "1955-06",
        recording_venue: "Columbia 30th Street Studio, New York",
        audio_channel: "mono",
        is_live: false,
        is_excerpt: false,
        excerpt_note: null,
        personal_note: "速度凌厉、节奏颗粒感极强的传奇首录。",
        releases: [
          {
            release_id: "syn-rel-gould55",
            content_id: "syn-rc-1",
            title: "Bach: The Goldberg Variations (1955)",
            label: "Columbia Masterworks",
            catalog_number: "ML 5060",
            release_year: 1956,
            country: "US",
            format: "LP",
            status: "confirmed",
            notes: "Six-Eye Mono",
            is_box_set: false,
            disc_count: 1,
            disc_start: 1,
            disc_end: 1,
            track_start: 1,
            track_end: 32,
            cover_url: null,
            items: [
              {
                id: "syn-ci-gould55",
                kind: "physical",
                status: "active",
                condition: "VG+ / VG+",
                shelf_location: "C1-02",
                acquired_on: "2024-08-19",
                notes: "美版六眼单声道",
                digital_copies: [
                  { id: "syn-dc-1", provenance: "rip", format_summary: "FLAC 24/96", verify_status: "verified", has_backup: true },
                ],
              },
            ],
          },
        ],
      },
      {
        recording_id: "syn-rec-gould-1981",
        performers: [{ role: "soloist", name: "Glenn Gould", artist_id: "syn-perf-gould" }],
        recording_year_start: 1981,
        recording_year_end: 1981,
        recording_date_text: "1981-04",
        recording_venue: "Columbia 30th Street Studio, New York",
        audio_channel: "stereo",
        is_live: false,
        is_excerpt: false,
        excerpt_note: null,
        personal_note: "晚年更沉静克制的数字重录，结构宏大。",
        releases: [
          {
            release_id: "syn-rel-gould81",
            content_id: "syn-rc-2",
            title: "Bach: Goldberg Variations (1981 Digital)",
            label: "CBS Masterworks",
            catalog_number: "IM 37779",
            release_year: 1982,
            country: "US",
            format: "CD",
            status: "confirmed",
            notes: null,
            is_box_set: false,
            disc_count: 1,
            disc_start: 1,
            disc_end: 1,
            track_start: 1,
            track_end: 32,
            cover_url: null,
            items: [
              {
                id: "syn-ci-gould81",
                kind: "physical",
                status: "active",
                condition: "NM / NM",
                shelf_location: "C1-03",
                acquired_on: "2025-03-04",
                notes: null,
                digital_copies: [],
              },
            ],
          },
        ],
      },
    ],
  },
  "syn-cl-op125": {
    work: {
      work_id: "syn-cl-op125",
      composer_artist_id: "syn-cl-beethoven",
      composer_display_name: "贝多芬",
      composer_canonical_name: "Ludwig van Beethoven",
      title: "第九交响曲「合唱」",
      original_title: "Sinfonie Nr. 9 d-Moll op. 125",
      nickname: "合唱",
      catalogue_system: "Op.",
      catalogue_number: "125",
      work_form: "symphony",
      key_signature: "d 小调",
      composition_year_text: "1824",
    },
    recordings: [
      {
        recording_id: "syn-rec-furtwangler-1951",
        performers: [{ role: "conductor", name: "Wilhelm Furtwängler", artist_id: "syn-perf-furt" }],
        recording_year_start: 1951,
        recording_year_end: 1951,
        recording_date_text: "1951-07-29",
        recording_venue: "Bayreuth Festspielhaus",
        audio_channel: "mono",
        is_live: true,
        is_excerpt: false,
        excerpt_note: null,
        personal_note: "1951 年拜罗伊特战后重开历史现场。",
        releases: [
          {
            release_id: "syn-rel-furt51",
            content_id: "syn-rc-3",
            title: "Beethoven: Symphony No. 9 (Bayreuth 1951)",
            label: "EMI Classics",
            catalog_number: "CDM 7 69801 2",
            release_year: 1988,
            country: "DE",
            format: "CD",
            status: "confirmed",
            notes: "西德初版",
            is_box_set: false,
            disc_count: 1,
            disc_start: 1,
            disc_end: 1,
            track_start: 1,
            track_end: 4,
            cover_url: null,
            items: [
              {
                id: "syn-ci-furt51",
                kind: "physical",
                status: "active",
                condition: "NM / VG+",
                shelf_location: "C2-11",
                acquired_on: "2025-07-29",
                notes: null,
                digital_copies: [],
              },
            ],
          },
        ],
      },
    ],
  },
};

function syntheticSearch(q: string): SearchResponseDTO {
  const needle = q.trim().toLowerCase();
  if (!needle) {
    return { query: "", mode: "empty", limit: 10, works: [], albums: [], people: [], catalogs: [] };
  }
  const works: SearchHitDTO[] = SYNTHETIC_CLASSICAL_WORKS.works
    .filter((w) => `${w.title} ${w.original_title ?? ""} ${w.composer_display_name} ${w.catalogue_system ?? ""} ${w.catalogue_number ?? ""}`.toLowerCase().includes(needle))
    .map((w) => ({
      id: w.work_id,
      group: "works",
      repertoire: "classical",
      title: w.title,
      subtitle: `${w.composer_display_name} · ${w.catalogue_system ?? ""} ${w.catalogue_number ?? ""}`.trim(),
      matched_field: "title",
      cover_url: w.cover_url,
      nav: { work_id: w.work_id },
    }));

  const albums: SearchHitDTO[] = SYNTHETIC_POP_ALBUMS
    .filter((a) => `${a.title} ${a.artist_display} ${a.first_release_year ?? ""}`.toLowerCase().includes(needle))
    .map((a) => ({
      id: a.releases[0]?.release.id ?? a.id,
      group: "albums",
      repertoire: "pop",
      title: a.title,
      subtitle: `${a.artist_display} · ${a.first_release_year ?? ""}`.trim(),
      matched_field: "title",
      cover_url: a.cover_url ?? null,
      nav: {
        view: "pop",
        work_id: a.work_id || a.id,
        ...(a.releases[0]?.release.id ? { release_id: a.releases[0].release.id } : {}),
        ...(a.primary_artist_id ? { artist_id: a.primary_artist_id } : {}),
      },
    }));

  const people: SearchHitDTO[] = [
    ...SYNTHETIC_POP_ARTISTS.filter((p) => `${p.display_name} ${p.canonical_name}`.toLowerCase().includes(needle)).map((p) => ({
      id: p.artist_id,
      group: "people",
      repertoire: "pop",
      title: p.display_name,
      subtitle: "流行艺人",
      matched_field: "name",
      cover_url: p.hero_image_url ?? null,
      nav: { view: "pop", artist_id: p.artist_id },
    })),
    ...SYNTHETIC_CLASSICAL_COMPOSERS.composers.filter((c) => `${c.display_name} ${c.canonical_name}`.toLowerCase().includes(needle)).map((c) => ({
      id: c.artist_id,
      group: "people",
      repertoire: "classical",
      title: c.display_name,
      subtitle: c.canonical_name,
      matched_field: "name",
      cover_url: c.hero_image_url,
      nav: { view: "classical", artist_id: c.artist_id },
    })),
    ...SYNTHETIC_CLASSICAL_PERFORMERS.performers.filter((p) => p.name.toLowerCase().includes(needle)).map((p) => ({
      id: p.artist_id ?? "",
      group: "people",
      repertoire: "classical",
      title: p.name,
      subtitle: `${p.recording_count} 录音`,
      matched_field: "name",
      cover_url: p.hero_image_url,
      nav: {
        view: "classical",
        ...(p.artist_id ? { artist_id: p.artist_id } : {}),
        recording_id: "syn-rec-1",
      },
    })),
  ];

  const catalogs: SearchHitDTO[] = [];
  for (const a of SYNTHETIC_POP_ALBUMS) {
    for (const rel of a.releases) {
      const cat = `${rel.release.label} ${rel.release.catalog_number} ${rel.release.barcode}`.toLowerCase();
      if (cat.includes(needle)) {
        catalogs.push({
          id: rel.release.id,
          group: "catalogs",
          repertoire: "pop",
          title: `${rel.release.label} ${rel.release.catalog_number}`.trim(),
          subtitle: `${a.title} · ${a.artist_display}`,
          matched_field: "catalog_number",
          cover_url: rel.cover_url ?? null,
          nav: {
            view: "pop",
            release_id: rel.release.id,
            work_id: a.work_id || a.id,
            ...(a.primary_artist_id ? { artist_id: a.primary_artist_id } : {}),
          },
        });
      }
    }
  }

  return { query: q, mode: "synthetic", limit: 10, works, albums, people, catalogs };
}

// ── Unified Mobile API Client ───────────────────────────────────────────────

export const mobileApi = {
  async getPopToday(mode: DataSourceMode): Promise<ApiPopTodayResponse> {
    if (mode === "synthetic") {
      return {
        on_this_day: [
          {
            work_id: "syn-pop-1",
            title: "恋人へ",
            artist_id: "syn-art-lamp",
            artist_name: "Lamp",
            release_year: 2004,
            first_release_date: "2004-02-11",
            match_precision: "month",
          },
        ],
        set_completed: [],
        long_unplayed: [
          {
            work_id: "syn-pop-2",
            title: "OK Computer",
            artist_id: "syn-art-radiohead",
            artist_name: "Radiohead",
            last_viewed_at: "2026-11-15T10:00:00Z",
            days_unviewed: 47,
          },
        ],
      };
    }
    return fetchJSON<ApiPopTodayResponse>("/api/v1/pop/today");
  },

  async listPopAlbums(
    mode: DataSourceMode,
    opts?: { view?: "summary" | "full"; decade?: string; sort?: "year" | "recent" | "title"; limit?: number; offset?: number }
  ): Promise<{ albums: ApiPopAlbum[]; total: number }> {
    if (mode === "synthetic") {
      let list = [...SYNTHETIC_POP_ALBUMS];
      if (opts?.decade) {
        const start = parseInt(opts.decade.slice(0, 4), 10);
        if (!Number.isNaN(start)) {
          list = list.filter((a) => a.first_release_year !== null && a.first_release_year >= start && a.first_release_year <= start + 9);
        }
      }
      if (opts?.sort === "recent") {
        list.sort((a, b) => (b.last_viewed_at ?? "").localeCompare(a.last_viewed_at ?? ""));
      } else if (opts?.sort === "title") {
        list.sort((a, b) => a.title.localeCompare(b.title));
      } else {
        list.sort((a, b) => (a.first_release_year ?? 9999) - (b.first_release_year ?? 9999));
      }
      return { albums: list, total: list.length };
    }
    const qs = new URLSearchParams();
    if (opts?.view) qs.set("view", opts.view);
    if (opts?.decade) qs.set("decade", opts.decade);
    if (opts?.sort) qs.set("sort", opts.sort);
    if (opts?.limit !== undefined) qs.set("limit", String(opts.limit));
    if (opts?.offset !== undefined) qs.set("offset", String(opts.offset));
    const q = qs.toString();
    return fetchJSON<{ albums: ApiPopAlbum[]; total: number }>(`/api/v1/pop/albums${q ? `?${q}` : ""}`);
  },

  async getPopAlbum(mode: DataSourceMode, id: string): Promise<ApiPopAlbum> {
    if (mode === "synthetic") {
      const found = SYNTHETIC_POP_ALBUMS.find((a) => a.id === id);
      if (!found) throw new Error("未找到该专辑");
      return found;
    }
    return fetchJSON<ApiPopAlbum>(`/api/v1/pop/albums/${encodeURIComponent(id)}`);
  },

  async listPopArtists(mode: DataSourceMode): Promise<{ artists: ApiPopArtist[]; total: number }> {
    if (mode === "synthetic") {
      return { artists: SYNTHETIC_POP_ARTISTS, total: SYNTHETIC_POP_ARTISTS.length };
    }
    return fetchJSON<{ artists: ApiPopArtist[]; total: number }>("/api/v1/pop/artists");
  },

  async getPopArtist(mode: DataSourceMode, id: string): Promise<ApiPopArtist> {
    if (mode === "synthetic") {
      const found = SYNTHETIC_POP_ARTISTS.find((a) => a.artist_id === id);
      if (!found) throw new Error("未找到该艺人");
      return found;
    }
    return fetchJSON<ApiPopArtist>(`/api/v1/pop/artists/${encodeURIComponent(id)}`);
  },

  async getTrackLyrics(mode: DataSourceMode, releaseId: string, disc: number, track: number): Promise<MobileTrackLyricsDTO | null> {
    if (mode === "synthetic") {
      if (releaseId === "syn-rel-lamp-cd" && track === 1) {
        return {
          id: "syn-lyr-1",
          release_id: releaseId,
          disc_number: disc,
          track_number: track,
          track_title: "恋人へ",
          plain_text: "風が冷たくなって\n冬の匂いがする\nあの日の約束を\nまだ覚えているよ",
          source: "manual",
          updated_at: "2026-01-01T00:00:00Z",
        };
      }
      return null;
    }
    try {
      return await fetchJSON<MobileTrackLyricsDTO>(
        `/api/v1/pop/lyrics?release_id=${encodeURIComponent(releaseId)}&disc=${disc}&track=${track}`
      );
    } catch {
      return null;
    }
  },

  async recordPopView(mode: DataSourceMode, workId: string): Promise<void> {
    if (mode === "synthetic") return;
    try {
      await fetch("/api/v1/pop/views", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ work_id: workId }),
      });
    } catch {
      // ignore silently in read-only mode
    }
  },

  async upsertWishlist(
    mode: DataSourceMode,
    payload: {
      artist_id: string;
      work_title: string;
      release_year?: number | null;
      release_type?: string;
      external_mbid?: string;
      note?: string;
    }
  ): Promise<void> {
    if (mode === "synthetic") {
      throw new Error("合成样本模式为只读，无法写入愿望单");
    }
    await fetchJSON("/api/v1/pop/wishlist", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
  },

  async deleteWishlist(mode: DataSourceMode, id: string): Promise<void> {
    if (mode === "synthetic") {
      throw new Error("合成样本模式为只读，无法删除愿望单");
    }
    await fetchJSON(`/api/v1/pop/wishlist/${encodeURIComponent(id)}`, { method: "DELETE" });
  },

  async listClassicalWorks(
    mode: DataSourceMode,
    opts?: { era?: string; form?: string; composer_id?: string; limit?: number; offset?: number }
  ): Promise<ClassicalWorksResponse> {
    if (mode === "synthetic") {
      return SYNTHETIC_CLASSICAL_WORKS;
    }
    const qs = new URLSearchParams();
    if (opts?.era) qs.set("era", opts.era);
    if (opts?.form) qs.set("form", opts.form);
    if (opts?.composer_id) qs.set("composer_id", opts.composer_id);
    if (opts?.limit !== undefined) qs.set("limit", String(opts.limit));
    if (opts?.offset !== undefined) qs.set("offset", String(opts.offset));
    const q = qs.toString();
    return fetchJSON<ClassicalWorksResponse>(`/api/v1/classical/works${q ? `?${q}` : ""}`);
  },

  async getClassicalWork(mode: DataSourceMode, workId: string): Promise<ClassicalWorkDetailResponse> {
    if (mode === "synthetic") {
      const found = SYNTHETIC_WORK_DETAILS[workId];
      if (!found) throw new Error("未找到该古典作品");
      return found;
    }
    return fetchJSON<ClassicalWorkDetailResponse>(`/api/v1/classical/works/${encodeURIComponent(workId)}`);
  },

  async listClassicalComposers(mode: DataSourceMode): Promise<ClassicalComposersResponse> {
    if (mode === "synthetic") {
      return SYNTHETIC_CLASSICAL_COMPOSERS;
    }
    return fetchJSON<ClassicalComposersResponse>("/api/v1/classical/composers");
  },

  async listClassicalUncatalogued(mode: DataSourceMode): Promise<ClassicalUncataloguedResponse> {
    if (mode === "synthetic") {
      const items = SYNTHETIC_CLASSICAL_COMPOSERS.uncatalogued_releases ?? [];
      return { uncatalogued_releases: items, total: items.length };
    }
    return fetchJSON<ClassicalUncataloguedResponse>("/api/v1/classical/uncatalogued");
  },

  async getClassicalComposerWorks(mode: DataSourceMode, composerId: string): Promise<ClassicalComposerWorksResponse> {
    if (mode === "synthetic") {
      const comp = SYNTHETIC_CLASSICAL_COMPOSERS.composers.find((c) => c.artist_id === composerId);
      if (!comp) throw new Error("未找到该作曲家");
      const works = SYNTHETIC_CLASSICAL_WORKS.works
        .filter((w) => w.composer_artist_id === composerId)
        .map((w) => ({
          work_id: w.work_id,
          title: w.title,
          original_title: w.original_title,
          nickname: w.nickname,
          catalogue_system: w.catalogue_system,
          catalogue_number: w.catalogue_number,
          work_form: w.work_form,
          key_signature: w.key_signature,
          composition_year_text: w.composition_year_text,
          recording_count: w.recording_count,
          has_live: w.has_live,
          has_excerpt_only: w.has_excerpt_only,
          cover_url: w.cover_url,
        }));
      return {
        composer: {
          artist_id: comp.artist_id,
          canonical_name: comp.canonical_name,
          display_name: comp.display_name,
          era: comp.era,
          birth_year: comp.birth_year,
          death_year: comp.death_year,
          hero_image_url: comp.hero_image_url,
        },
        works,
      };
    }
    return fetchJSON<ClassicalComposerWorksResponse>(
      `/api/v1/classical/composers/${encodeURIComponent(composerId)}/works`
    );
  },

  async listClassicalPerformers(mode: DataSourceMode): Promise<ClassicalPerformersResponse> {
    if (mode === "synthetic") {
      return SYNTHETIC_CLASSICAL_PERFORMERS;
    }
    return fetchJSON<ClassicalPerformersResponse>("/api/v1/classical/performers");
  },

  async getClassicalPerformer(mode: DataSourceMode, key: string): Promise<ClassicalPerformerDetailResponse> {
    if (mode === "synthetic") {
      const perf = SYNTHETIC_CLASSICAL_PERFORMERS.performers.find((p) => p.performer_key === key);
      if (!perf) throw new Error("未找到该演奏家/指挥");
      const recs = Object.values(SYNTHETIC_WORK_DETAILS).flatMap((wd) =>
        wd.recordings
          .filter((r) => r.performers.some((p) => p.artist_id === key || `name:${p.name.toLowerCase()}` === key))
          .map((r) => ({
            recording_id: r.recording_id,
            work_id: wd.work.work_id,
            work_title: wd.work.title,
            work_original_title: wd.work.original_title,
            composer_artist_id: wd.work.composer_artist_id,
            composer_display_name: wd.work.composer_display_name,
            catalogue_system: wd.work.catalogue_system,
            catalogue_number: wd.work.catalogue_number,
            performer_roles: r.performers.filter((p) => p.artist_id === key).map((p) => p.role),
            performers: r.performers,
            recording_year_start: r.recording_year_start,
            recording_date_text: r.recording_date_text,
            recording_venue: r.recording_venue,
            audio_channel: r.audio_channel,
            is_live: r.is_live,
            is_excerpt: r.is_excerpt,
            cover_url: null,
            releases: r.releases.map((rel) => ({
              release_id: rel.release_id,
              title: rel.title,
              label: rel.label,
              catalog_number: rel.catalog_number,
              release_year: rel.release_year,
              format: rel.format,
              is_box_set: rel.is_box_set,
              disc_count: rel.disc_count,
              cover_url: rel.cover_url,
            })),
          }))
      );
      return { performer: perf, recordings: recs };
    }
    return fetchJSON<ClassicalPerformerDetailResponse>(
      `/api/v1/classical/performers/${encodeURIComponent(key)}`
    );
  },

  async search(mode: DataSourceMode, query: string, limit = 10): Promise<SearchResponseDTO> {
    if (mode === "synthetic") {
      return syntheticSearch(query);
    }
    const q = query.trim();
    if (!q) {
      return { query: "", mode: "empty", limit, works: [], albums: [], people: [], catalogs: [] };
    }
    return fetchJSON<SearchResponseDTO>(
      `/api/v1/search?q=${encodeURIComponent(q)}&limit=${limit}`
    );
  },

  async intakeSearch(params: {
    barcode?: string;
    catno?: string;
    label?: string;
    artist?: string;
    title?: string;
  }): Promise<IntakeSearchResponse> {
    const qs = new URLSearchParams();
    if (params.barcode?.trim()) qs.set("barcode", params.barcode.trim());
    if (params.catno?.trim()) qs.set("catno", params.catno.trim());
    if (params.label?.trim()) qs.set("label", params.label.trim());
    if (params.artist?.trim()) qs.set("artist", params.artist.trim());
    if (params.title?.trim()) qs.set("title", params.title.trim());
    return fetchJSON<IntakeSearchResponse>(`/api/v1/intake/search?${qs.toString()}`);
  },

  async intakePreview(rawBody: string | Record<string, unknown>): Promise<IntakePreviewResponse> {
    const body = typeof rawBody === "string" ? rawBody : JSON.stringify(rawBody);
    return fetchJSON<IntakePreviewResponse>("/api/v1/intake/preview", {
      method: "POST",
      headers: { "Content-Type": typeof rawBody === "string" ? "text/plain" : "application/json" },
      body,
    });
  },

  async intakeCommit(rawBody: string | Record<string, unknown>): Promise<IntakeCommitResponse> {
    const body = typeof rawBody === "string" ? rawBody : JSON.stringify(rawBody);
    return fetchJSON<IntakeCommitResponse>("/api/v1/intake/commit", {
      method: "POST",
      headers: { "Content-Type": typeof rawBody === "string" ? "text/plain" : "application/json" },
      body,
    });
  },

  async intakePullPreview(mode: DataSourceMode): Promise<IntakePullPreviewResponse> {
    if (mode === "synthetic") {
      throw new Error("合成样本模式为只读，无法拉取云端待入库队列");
    }
    return fetchJSON<IntakePullPreviewResponse>("/api/v1/intake/pull-preview", {
      method: "POST",
    });
  },

  async intakePullCommit(mode: DataSourceMode): Promise<IntakePullCommitResponse> {
    if (mode === "synthetic") {
      throw new Error("合成样本模式为只读，无法同步云端入库队列");
    }
    return fetchJSON<IntakePullCommitResponse>("/api/v1/intake/pull-commit", {
      method: "POST",
    });
  },
};
