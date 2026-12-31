/**
 * Classical Hall V3.2 Mock Dataset (strictly aligned with api-types.ts & Contract §3.2)
 *
 * Converted from frozen prototype `musiclib-classical-v3.2-pk.html`:
 *   - Goldberg Variations (BWV 988) with 2 / 5 / 20 recording tiers
 *   - Beethoven Symphony No. 9 (Op. 125 "合唱") with 3 recordings
 *   - Composers & works without mock details return empty arrays (never jump wrong pages)
 *
 * Redline: ZERO hand-drawn / SVG fake covers. Only real `/covers/goldberg1955.jpg`
 * (for rel-ml5060) and `cover_url: null` (96px no-cover empty state).
 */
import type {
  ClassicalComposerProfile,
  ClassicalComposerSummary,
  ClassicalComposerWork,
  ClassicalComposerWorksResponse,
  ClassicalComposersResponse,
  ClassicalCurationWork,
  ClassicalEra,
  ClassicalRecording,
  ClassicalSearchComposer,
  ClassicalSearchIndexResponse,
  ClassicalSearchNote,
  ClassicalSearchPerformer,
  ClassicalSearchRelease,
  ClassicalSearchWork,
  ClassicalWorkDetailResponse,
  ClassicalWorkHeader,
  PerformerRole,
} from "./api-types.ts";
import type {
  ClassicalDatasetMode,
  ClassicalGoldbergScale,
} from "./classicalModel.ts";

interface ComposerSeed {
  artist_id: string;
  canonical_name: string;
  display_name: string;
  era: ClassicalEra;
  birth_year: number;
  death_year: number;
  aliases: string[];
  mock_work_count: number;
  mock_recording_count: number;
}

const ALL_COMPOSERS: readonly ComposerSeed[] = [
  {
    artist_id: "art-bach",
    canonical_name: "Johann Sebastian Bach",
    display_name: "巴赫",
    era: "baroque",
    birth_year: 1685,
    death_year: 1750,
    aliases: ["Bach", "JSB", "J.S. Bach", "巴哈"],
    mock_work_count: 4,
    mock_recording_count: 5,
  },
  {
    artist_id: "art-vivaldi",
    canonical_name: "Antonio Vivaldi",
    display_name: "维瓦尔第",
    era: "baroque",
    birth_year: 1678,
    death_year: 1741,
    aliases: ["Vivaldi"],
    mock_work_count: 0,
    mock_recording_count: 0,
  },
  {
    artist_id: "art-handel",
    canonical_name: "George Frideric Handel",
    display_name: "亨德尔",
    era: "baroque",
    birth_year: 1685,
    death_year: 1759,
    aliases: ["Handel"],
    mock_work_count: 0,
    mock_recording_count: 0,
  },
  {
    artist_id: "art-beethoven",
    canonical_name: "Ludwig van Beethoven",
    display_name: "贝多芬",
    era: "classical",
    birth_year: 1770,
    death_year: 1827,
    aliases: ["Beethoven", "LvB"],
    mock_work_count: 3,
    mock_recording_count: 3,
  },
  {
    artist_id: "art-mozart",
    canonical_name: "Wolfgang Amadeus Mozart",
    display_name: "莫扎特",
    era: "classical",
    birth_year: 1756,
    death_year: 1791,
    aliases: ["Mozart"],
    mock_work_count: 0,
    mock_recording_count: 0,
  },
  {
    artist_id: "art-haydn",
    canonical_name: "Joseph Haydn",
    display_name: "海顿",
    era: "classical",
    birth_year: 1732,
    death_year: 1809,
    aliases: ["Haydn"],
    mock_work_count: 0,
    mock_recording_count: 0,
  },
  {
    artist_id: "art-mahler",
    canonical_name: "Gustav Mahler",
    display_name: "马勒",
    era: "romantic",
    birth_year: 1860,
    death_year: 1911,
    aliases: ["Mahler"],
    mock_work_count: 0,
    mock_recording_count: 0,
  },
  {
    artist_id: "art-brahms",
    canonical_name: "Johannes Brahms",
    display_name: "勃拉姆斯",
    era: "romantic",
    birth_year: 1833,
    death_year: 1897,
    aliases: ["Brahms"],
    mock_work_count: 0,
    mock_recording_count: 0,
  },
  {
    artist_id: "art-chopin",
    canonical_name: "Frédéric Chopin",
    display_name: "肖邦",
    era: "romantic",
    birth_year: 1810,
    death_year: 1849,
    aliases: ["Chopin"],
    mock_work_count: 0,
    mock_recording_count: 0,
  },
  {
    artist_id: "art-debussy",
    canonical_name: "Claude Debussy",
    display_name: "德彪西",
    era: "modern",
    birth_year: 1862,
    death_year: 1918,
    aliases: ["Debussy"],
    mock_work_count: 0,
    mock_recording_count: 0,
  },
  {
    artist_id: "art-shostakovich",
    canonical_name: "Dmitri Shostakovich",
    display_name: "肖斯塔科维奇",
    era: "modern",
    birth_year: 1906,
    death_year: 1975,
    aliases: ["Shostakovich", "DSCH"],
    mock_work_count: 0,
    mock_recording_count: 0,
  },
];

const SPARSE_COMPOSER_IDS = new Set([
  "art-bach",
  "art-beethoven",
  "art-mozart",
]);

interface WorkMetaSeed extends ClassicalWorkHeader {
  aliases: string[];
  has_mock_recordings: boolean;
}

const WORK_SEEDS: Record<string, WorkMetaSeed> = {
  "w-bwv988": {
    work_id: "w-bwv988",
    composer_artist_id: "art-bach",
    composer_display_name: "巴赫",
    composer_canonical_name: "Johann Sebastian Bach",
    title: "哥德堡变奏曲",
    original_title: "Goldberg-Variationen",
    nickname: null,
    catalogue_system: "BWV",
    catalogue_number: "988",
    work_form: "keyboard",
    key_signature: "G major",
    composition_year_text: "1741",
    aliases: ["Goldberg", "Goldberg Variations", "BWV 988", "BWV988", "哥德堡"],
    has_mock_recordings: true,
  },
  "w-wtc": {
    work_id: "w-wtc",
    composer_artist_id: "art-bach",
    composer_display_name: "巴赫",
    composer_canonical_name: "Johann Sebastian Bach",
    title: "平均律钢琴曲集",
    original_title: "Das Wohltemperierte Klavier",
    nickname: null,
    catalogue_system: "BWV",
    catalogue_number: "846–893",
    work_form: "keyboard",
    key_signature: null,
    composition_year_text: "1722/1742",
    aliases: ["WTC", "Well-Tempered Clavier", "BWV 846"],
    has_mock_recordings: false,
  },
  "w-partitas": {
    work_id: "w-partitas",
    composer_artist_id: "art-bach",
    composer_display_name: "巴赫",
    composer_canonical_name: "Johann Sebastian Bach",
    title: "帕蒂塔组曲",
    original_title: "Sechs Partiten",
    nickname: null,
    catalogue_system: "BWV",
    catalogue_number: "825–830",
    work_form: "keyboard",
    key_signature: null,
    composition_year_text: "1726–1730",
    aliases: ["Six Partitas", "Partitas"],
    has_mock_recordings: false,
  },
  "w-cello": {
    work_id: "w-cello",
    composer_artist_id: "art-bach",
    composer_display_name: "巴赫",
    composer_canonical_name: "Johann Sebastian Bach",
    title: "无伴奏大提琴组曲",
    original_title: "Sechs Suiten für Violoncello solo",
    nickname: null,
    catalogue_system: "BWV",
    catalogue_number: "1007–1012",
    work_form: "chamber",
    key_signature: null,
    composition_year_text: "c.1720",
    aliases: ["Cello Suites", "无伴奏大提琴"],
    has_mock_recordings: false,
  },
  "w-op125": {
    work_id: "w-op125",
    composer_artist_id: "art-beethoven",
    composer_display_name: "贝多芬",
    composer_canonical_name: "Ludwig van Beethoven",
    title: "第九交响曲",
    original_title: "Symphonie Nr. 9 d-Moll",
    nickname: "合唱",
    catalogue_system: "Op.",
    catalogue_number: "125",
    work_form: "symphony",
    key_signature: "D minor",
    composition_year_text: "1824",
    aliases: [
      "贝九",
      "合唱",
      "Beethoven 9",
      "Symphony No. 9",
      "Choral",
      "Op. 125",
      "Op125",
    ],
    has_mock_recordings: true,
  },
  "w-op67": {
    work_id: "w-op67",
    composer_artist_id: "art-beethoven",
    composer_display_name: "贝多芬",
    composer_canonical_name: "Ludwig van Beethoven",
    title: "第五交响曲",
    original_title: "Symphonie Nr. 5 c-Moll",
    nickname: "命运",
    catalogue_system: "Op.",
    catalogue_number: "67",
    work_form: "symphony",
    key_signature: "C minor",
    composition_year_text: "1808",
    aliases: ["贝五", "命运", "Beethoven 5", "Op. 67"],
    has_mock_recordings: false,
  },
  "w-op111": {
    work_id: "w-op111",
    composer_artist_id: "art-beethoven",
    composer_display_name: "贝多芬",
    composer_canonical_name: "Ludwig van Beethoven",
    title: "第三十二号钢琴奏鸣曲",
    original_title: "Klaviersonate Nr. 32 c-Moll",
    nickname: null,
    catalogue_system: "Op.",
    catalogue_number: "111",
    work_form: "sonata",
    key_signature: "C minor",
    composition_year_text: "1822",
    aliases: ["Op. 111", "Sonata 32"],
    has_mock_recordings: false,
  },
};

const GOLDBERG_CORE: ClassicalRecording[] = [
  {
    recording_id: "rec-gould-1955",
    performers: [
      { role: "soloist", name: "Glenn Gould", artist_id: "art-gould" },
    ],
    recording_year_start: 1955,
    recording_year_end: 1955,
    recording_date_text: "1955-06",
    recording_venue: "CBS 30th Street Studio, New York",
    audio_channel: "mono",
    is_live: false,
    is_excerpt: false,
    excerpt_note: null,
    personal_note: null,
    releases: [
      {
        release_id: "rel-ml5060",
        content_id: "rc-ml5060",
        title: "Columbia Masterworks ML 5060 · 美版首压黑胶",
        label: "Columbia Masterworks",
        catalog_number: "ML 5060",
        release_year: 1956,
        country: "US",
        format: "LP",
        status: "confirmed",
        notes: "6-Eye 首压",
        is_box_set: false,
        disc_count: 1,
        disc_start: 1,
        disc_end: 1,
        track_start: 1,
        track_end: 32,
        cover_url: "/covers/goldberg1955.jpg",
        items: [
          {
            id: "item-ml5060-1",
            kind: "physical",
            status: "active",
            condition: "NM-",
            shelf_location: "A-04",
            acquired_on: "2023-11-12",
            notes: "单声道颗粒感与锐利速度极具冲击力，封套边角完好。",
            digital_copies: [],
          },
        ],
      },
    ],
  },
  {
    recording_id: "rec-gould-1981",
    performers: [
      { role: "soloist", name: "Glenn Gould", artist_id: "art-gould" },
    ],
    recording_year_start: 1981,
    recording_year_end: 1981,
    recording_date_text: "1981-04/05",
    recording_venue: "CBS 30th Street Studio, New York",
    audio_channel: "stereo",
    is_live: false,
    is_excerpt: false,
    excerpt_note: null,
    personal_note:
      "晚年回望版：咏叹调与慢板变奏的复调线条极其冷静克制，与 1955 年的少年锋芒构成完整对照。",
    releases: [
      {
        release_id: "rel-im37779",
        content_id: "rc-im37779",
        title: "CBS Masterworks IM 37779 · 首版黑胶",
        label: "CBS Masterworks",
        catalog_number: "IM 37779",
        release_year: 1982,
        country: "US",
        format: "LP",
        status: "confirmed",
        notes: "首版压片",
        is_box_set: false,
        disc_count: 1,
        disc_start: 1,
        disc_end: 1,
        track_start: 1,
        track_end: 32,
        cover_url: null,
        items: [
          {
            id: "item-im37779-1",
            kind: "physical",
            status: "active",
            condition: "NM",
            shelf_location: "A-05",
            acquired_on: "2024-06-15",
            notes: "底噪极静，第 25 变奏的弱音层次最耐听。",
            digital_copies: [],
          },
          {
            id: "item-im37779-2",
            kind: "physical",
            status: "active",
            condition: "Sealed",
            shelf_location: "B-12",
            acquired_on: "2025-01-08",
            notes: null,
            digital_copies: [],
          },
        ],
      },
      {
        release_id: "rel-sicc10085",
        content_id: "rc-sicc10085",
        title: "Sony Classical SICC-10085 · 日版 SACD 再版",
        label: "Sony Classical",
        catalog_number: "SICC-10085",
        release_year: 2002,
        country: "JP",
        format: "SACD",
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
            id: "item-sicc10085-1",
            kind: "physical",
            status: "active",
            condition: "NM",
            shelf_location: "CD-02",
            acquired_on: "2024-02-20",
            notes: null,
            digital_copies: [
              {
                id: "dc-sicc10085-1",
                provenance: "cd_rip",
                format_summary: "FLAC 16bit/44.1kHz",
                verify_status: "verified",
                has_backup: true,
              },
            ],
          },
        ],
      },
    ],
  },
];

const GOLDBERG_EXTRA_3: ClassicalRecording[] = [
  {
    recording_id: "rec-gould-1959-live",
    performers: [
      { role: "soloist", name: "Glenn Gould", artist_id: "art-gould" },
    ],
    recording_year_start: 1959,
    recording_year_end: 1959,
    recording_date_text: "1959-08-25",
    recording_venue: "Salzburg Festival",
    audio_channel: "mono",
    is_live: true,
    is_excerpt: false,
    excerpt_note: null,
    personal_note: null,
    releases: [
      {
        release_id: "rel-smk52685",
        content_id: "rc-smk52685",
        title: "Sony Classical SMK 52685 · 萨尔茨堡现场版",
        label: "Sony Classical",
        catalog_number: "SMK 52685",
        release_year: 1993,
        country: "EU",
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
            id: "item-smk52685-1",
            kind: "physical",
            status: "active",
            condition: "NM",
            shelf_location: "CD-03",
            acquired_on: null,
            notes: null,
            digital_copies: [
              {
                id: "dc-smk52685-1",
                provenance: "cd_rip",
                format_summary: "FLAC 16bit/44.1kHz",
                verify_status: "verified",
                has_backup: false,
              },
            ],
          },
        ],
      },
    ],
  },
  {
    recording_id: "rec-gould-1954-excerpt",
    performers: [
      { role: "soloist", name: "Glenn Gould", artist_id: "art-gould" },
    ],
    recording_year_start: 1954,
    recording_year_end: 1954,
    recording_date_text: "1954-06",
    recording_venue: "CBC Broadcast Studio, Toronto",
    audio_channel: "mono",
    is_live: false,
    is_excerpt: true,
    excerpt_note: "CBC 广播选段",
    personal_note: null,
    releases: [
      {
        release_id: "rel-cbc1954",
        content_id: "rc-cbc1954",
        title: "Glenn Gould: The Complete Original Jacket Collection",
        label: "Sony BMG",
        catalog_number: "88697147952",
        release_year: 2007,
        country: "US",
        format: "CD",
        status: "confirmed",
        notes: "原装封套复刻碟",
        is_box_set: true,
        disc_count: 80,
        disc_start: 14,
        disc_end: 14,
        track_start: 1,
        track_end: 16,
        cover_url: null,
        items: [
          {
            id: "item-cbc1954-1",
            kind: "physical",
            status: "active",
            condition: "NM",
            shelf_location: "书房大架",
            acquired_on: null,
            notes: null,
            digital_copies: [],
          },
        ],
      },
    ],
  },
  {
    recording_id: "rec-schiff-2003",
    performers: [
      { role: "soloist", name: "András Schiff", artist_id: null },
    ],
    recording_year_start: 2003,
    recording_year_end: 2003,
    recording_date_text: "2003-10",
    recording_venue: "Stadtcasino, Basel",
    audio_channel: "stereo",
    is_live: true,
    is_excerpt: false,
    excerpt_note: null,
    personal_note: null,
    releases: [
      {
        release_id: "rel-ecm1825",
        content_id: "rc-ecm1825",
        title: "ECM New Series 1825 · 德版首压 CD",
        label: "ECM Records",
        catalog_number: "ECM 1825",
        release_year: 2003,
        country: "DE",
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
            id: "item-ecm1825-1",
            kind: "physical",
            status: "active",
            condition: "NM",
            shelf_location: "CD-09",
            acquired_on: null,
            notes: null,
            digital_copies: [],
          },
        ],
      },
    ],
  },
];

const EXTRA_15_SEED: ReadonlyArray<
  [year: number, name: string, live: boolean, excerpt: boolean]
> = [
  [1933, "Wanda Landowska", false, false],
  [1945, "Claudio Arrau", false, false],
  [1957, "Rosalyn Tureck", false, false],
  [1965, "Gustav Leonhardt", false, false],
  [1968, "Wilhelm Kempff", false, false],
  [1976, "Trevor Pinnock", false, false],
  [1983, "András Schiff", false, false],
  [1989, "Keith Jarrett", false, false],
  [1992, "Tatiana Nikolayeva", true, false],
  [1994, "Pierre Hantaï", false, false],
  [2000, "Murray Perahia", false, false],
  [2008, "Simone Dinnerstein", false, false],
  [2015, "Igor Levit", false, false],
  [2018, "Mahan Esfahani", false, false],
  [2020, "Víkingur Ólafsson", false, true],
];

const SYM9_RECORDINGS: ClassicalRecording[] = [
  {
    recording_id: "rec-sym9-1951",
    performers: [
      { role: "conductor", name: "Wilhelm Furtwängler", artist_id: null },
      { role: "orchestra", name: "Bayreuth Festival Orchestra", artist_id: null },
      { role: "ensemble", name: "Bayreuth Festival Chorus", artist_id: null },
      { role: "vocalist", name: "Elisabeth Schwarzkopf", artist_id: null },
      { role: "vocalist", name: "Elisabeth Höngen", artist_id: null },
      { role: "vocalist", name: "Hans Hopf", artist_id: null },
      { role: "vocalist", name: "Otto Edelmann", artist_id: null },
    ],
    recording_year_start: 1951,
    recording_year_end: 1951,
    recording_date_text: "1951-07-29",
    recording_venue: "Bayreuther Festspielhaus",
    audio_channel: "mono",
    is_live: true,
    is_excerpt: false,
    excerpt_note: null,
    personal_note: "战后拜罗伊特重开传奇现场，末乐章的戏剧张力无可替代。",
    releases: [
      {
        release_id: "rel-emi69801",
        content_id: "rc-emi69801",
        title: "EMI Références CDH 7 69801 2 · 西德版 CD",
        label: "EMI Classics",
        catalog_number: "CDH 7 69801 2",
        release_year: 1989,
        country: "DE",
        format: "CD",
        status: "confirmed",
        notes: null,
        is_box_set: false,
        disc_count: 1,
        disc_start: 1,
        disc_end: 1,
        track_start: 1,
        track_end: 4,
        cover_url: null,
        items: [
          {
            id: "item-emi69801-1",
            kind: "physical",
            status: "active",
            condition: "NM",
            shelf_location: "CD-14",
            acquired_on: "2023-05-10",
            notes: null,
            digital_copies: [
              {
                id: "dc-emi69801-1",
                provenance: "cd_rip",
                format_summary: "FLAC 16bit/44.1kHz",
                verify_status: "verified",
                has_backup: false,
              },
            ],
          },
        ],
      },
    ],
  },
  {
    recording_id: "rec-sym9-1963",
    performers: [
      { role: "conductor", name: "Herbert von Karajan", artist_id: null },
      { role: "orchestra", name: "Berliner Philharmoniker", artist_id: null },
      { role: "ensemble", name: "Wiener Singverein", artist_id: null },
      { role: "vocalist", name: "Gundula Janowitz", artist_id: null },
      { role: "vocalist", name: "Hilde Rössel-Majdan", artist_id: null },
      { role: "vocalist", name: "Waldemar Kmentt", artist_id: null },
      { role: "vocalist", name: "Walter Berry", artist_id: null },
    ],
    recording_year_start: 1962,
    recording_year_end: 1962,
    recording_date_text: "1962-10",
    recording_venue: "Jesus-Christus-Kirche, Berlin",
    audio_channel: "stereo",
    is_live: false,
    is_excerpt: false,
    excerpt_note: null,
    personal_note: null,
    releases: [
      {
        release_id: "rel-dg138908",
        content_id: "rc-dg138908",
        title: "Deutsche Grammophon 138 908 · 德版大禾花首压 LP",
        label: "Deutsche Grammophon",
        catalog_number: "138 908",
        release_year: 1963,
        country: "DE",
        format: "LP",
        status: "confirmed",
        notes: "Alle Hersteller",
        is_box_set: true,
        disc_count: 8,
        disc_start: 7,
        disc_end: 8,
        track_start: 1,
        track_end: 4,
        cover_url: null,
        items: [
          {
            id: "item-dg138908-1",
            kind: "physical",
            status: "active",
            condition: "NM-",
            shelf_location: "A-12",
            acquired_on: "2024-09-01",
            notes: "铜管辉煌、声场宏大，1963 全集里最常拿出来放的一张。",
            digital_copies: [],
          },
        ],
      },
    ],
  },
  {
    recording_id: "rec-sym9-2000",
    performers: [
      { role: "conductor", name: "Claudio Abbado", artist_id: null },
      { role: "orchestra", name: "Berliner Philharmoniker", artist_id: null },
      { role: "ensemble", name: "Swedish Radio Choir", artist_id: null },
      { role: "vocalist", name: "Karita Mattila", artist_id: null },
      { role: "vocalist", name: "Violeta Urmana", artist_id: null },
      { role: "vocalist", name: "Thomas Moser", artist_id: null },
      { role: "vocalist", name: "Thomas Quasthoff", artist_id: null },
    ],
    recording_year_start: 2000,
    recording_year_end: 2000,
    recording_date_text: "2000-05",
    recording_venue: "Philharmonie, Berlin",
    audio_channel: "stereo",
    is_live: true,
    is_excerpt: false,
    excerpt_note: null,
    personal_note: null,
    releases: [
      {
        release_id: "rel-dg469000",
        content_id: "rc-dg469000",
        title: "Deutsche Grammophon 469 000-2 · 现代现场全集版",
        label: "Deutsche Grammophon",
        catalog_number: "469 000-2",
        release_year: 2000,
        country: "DE",
        format: "CD",
        status: "confirmed",
        notes: null,
        is_box_set: false,
        disc_count: 1,
        disc_start: 1,
        disc_end: 1,
        track_start: 1,
        track_end: 4,
        cover_url: null,
        items: [
          {
            id: "item-dg469000-1",
            kind: "physical",
            status: "active",
            condition: "NM",
            shelf_location: "CD-18",
            acquired_on: null,
            notes: null,
            digital_copies: [],
          },
        ],
      },
    ],
  },
];

const PERFORMER_ALIASES: Readonly<Record<string, string[]>> = {
  "Glenn Gould": ["古尔德", "格伦古尔德", "格伦·古尔德", "Gould"],
  "Wilhelm Furtwängler": ["富特文格勒", "Furtwangler"],
  "Herbert von Karajan": ["卡拉扬", "Karajan"],
  "Claudio Abbado": ["阿巴多", "Abbado"],
  "András Schiff": ["席夫", "Schiff"],
};

export function buildMockGoldbergRecordings(
  scale: ClassicalGoldbergScale
): ClassicalRecording[] {
  if (scale === 2) return GOLDBERG_CORE;
  if (scale === 5) {
    return [...GOLDBERG_CORE, ...GOLDBERG_EXTRA_3].sort(
      (a, b) => (a.recording_year_start ?? 9999) - (b.recording_year_start ?? 9999)
    );
  }
  const extra15: ClassicalRecording[] = EXTRA_15_SEED.map(
    ([year, name, live, excerpt], idx) => ({
      recording_id: `rec-gb-extra-${idx}`,
      performers: [{ role: "soloist", name, artist_id: null }],
      recording_year_start: year,
      recording_year_end: year,
      recording_date_text: String(year),
      recording_venue: "示意录音数据",
      audio_channel: year < 1958 ? "mono" : "stereo",
      is_live: live,
      is_excerpt: excerpt,
      excerpt_note: excerpt ? "精选变奏" : null,
      personal_note: null,
      releases: [
        {
          release_id: `rel-cat-${4010 + idx}`,
          content_id: `rc-cat-${4010 + idx}`,
          title: `Archive Edition CAT-${4010 + idx}`,
          label: "示意厂牌",
          catalog_number: `CAT-${4010 + idx}`,
          release_year: year + 1,
          country: null,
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
              id: `item-cat-${4010 + idx}-1`,
              kind: "physical",
              status: "active",
              condition: "NM",
              shelf_location: "已入柜",
              acquired_on: null,
              notes: null,
              digital_copies: [],
            },
          ],
        },
      ],
    })
  );
  return [...GOLDBERG_CORE, ...GOLDBERG_EXTRA_3, ...extra15].sort(
    (a, b) => (a.recording_year_start ?? 9999) - (b.recording_year_start ?? 9999)
  );
}

function toComposerProfile(seed: ComposerSeed): ClassicalComposerProfile {
  return {
    artist_id: seed.artist_id,
    canonical_name: seed.canonical_name,
    display_name: seed.display_name,
    era: seed.era,
    birth_year: seed.birth_year,
    death_year: seed.death_year,
    hero_image_url: null,
  };
}

export function getMockComposers(
  dataset: ClassicalDatasetMode,
  scale: ClassicalGoldbergScale
): ClassicalComposersResponse {
  const pool =
    dataset === "sparse"
      ? ALL_COMPOSERS.filter((c) => SPARSE_COMPOSER_IDS.has(c.artist_id))
      : ALL_COMPOSERS;

  const composers: ClassicalComposerSummary[] = pool.map((c) => {
    let workCount = c.mock_work_count;
    let recCount = c.mock_recording_count;
    if (dataset === "sparse") {
      if (c.artist_id === "art-bach") {
        workCount = 2;
        recCount = scale;
      } else if (c.artist_id === "art-beethoven") {
        workCount = 1;
        recCount = 1;
      } else {
        workCount = 0;
        recCount = 0;
      }
    } else if (c.artist_id === "art-bach") {
      recCount = scale + 3;
    }
    return {
      artist_id: c.artist_id,
      canonical_name: c.canonical_name,
      display_name: c.display_name,
      era: c.era,
      birth_year: c.birth_year,
      death_year: c.death_year,
      work_count: workCount,
      recording_count: recCount,
      hero_image_url: null,
    };
  });

  const goldbergWork = WORK_SEEDS["w-bwv988"];
  const sym9Work = WORK_SEEDS["w-op125"];
  const curation_works: ClassicalCurationWork[] =
    dataset === "sparse"
      ? [
          {
            work_id: goldbergWork.work_id,
            composer_artist_id: goldbergWork.composer_artist_id,
            composer_display_name: goldbergWork.composer_display_name,
            title: goldbergWork.title,
            nickname: goldbergWork.nickname,
            catalogue_system: goldbergWork.catalogue_system,
            catalogue_number: goldbergWork.catalogue_number,
            recording_count: scale,
          },
        ]
      : [
          {
            work_id: goldbergWork.work_id,
            composer_artist_id: goldbergWork.composer_artist_id,
            composer_display_name: goldbergWork.composer_display_name,
            title: goldbergWork.title,
            nickname: goldbergWork.nickname,
            catalogue_system: goldbergWork.catalogue_system,
            catalogue_number: goldbergWork.catalogue_number,
            recording_count: scale,
          },
          {
            work_id: sym9Work.work_id,
            composer_artist_id: sym9Work.composer_artist_id,
            composer_display_name: sym9Work.composer_display_name,
            title: sym9Work.title,
            nickname: sym9Work.nickname,
            catalogue_system: sym9Work.catalogue_system,
            catalogue_number: sym9Work.catalogue_number,
            recording_count: SYM9_RECORDINGS.length,
          },
        ].sort(
          (a, b) =>
            b.recording_count - a.recording_count ||
            a.title.localeCompare(b.title)
        );

  return {
    summary: {
      composer_count: composers.length,
      work_count: composers.reduce((sum, c) => sum + c.work_count, 0),
      recording_count: composers.reduce((sum, c) => sum + c.recording_count, 0),
    },
    curation_works,
    composers,
  };
}

export function getMockComposerWorks(
  artistId: string,
  scale: ClassicalGoldbergScale
): ClassicalComposerWorksResponse | null {
  const seed = ALL_COMPOSERS.find((c) => c.artist_id === artistId);
  if (!seed) return null;

  const works: ClassicalComposerWork[] = Object.values(WORK_SEEDS)
    .filter((w) => w.composer_artist_id === artistId)
    .map((w) => {
      if (w.work_id === "w-bwv988") {
        const recs = buildMockGoldbergRecordings(scale);
        return {
          work_id: w.work_id,
          title: w.title,
          original_title: w.original_title,
          nickname: w.nickname,
          catalogue_system: w.catalogue_system,
          catalogue_number: w.catalogue_number,
          work_form: w.work_form,
          key_signature: w.key_signature,
          composition_year_text: w.composition_year_text,
          recording_count: recs.length,
          has_live: recs.some((r) => r.is_live),
          has_excerpt_only: recs.length > 0 && recs.every((r) => r.is_excerpt),
        };
      }
      if (w.work_id === "w-op125") {
        return {
          work_id: w.work_id,
          title: w.title,
          original_title: w.original_title,
          nickname: w.nickname,
          catalogue_system: w.catalogue_system,
          catalogue_number: w.catalogue_number,
          work_form: w.work_form,
          key_signature: w.key_signature,
          composition_year_text: w.composition_year_text,
          recording_count: SYM9_RECORDINGS.length,
          has_live: SYM9_RECORDINGS.some((r) => r.is_live),
          has_excerpt_only: false,
        };
      }
      return {
        work_id: w.work_id,
        title: w.title,
        original_title: w.original_title,
        nickname: w.nickname,
        catalogue_system: w.catalogue_system,
        catalogue_number: w.catalogue_number,
        work_form: w.work_form,
        key_signature: w.key_signature,
        composition_year_text: w.composition_year_text,
        recording_count: 0,
        has_live: false,
        has_excerpt_only: false,
      };
    });

  return {
    composer: toComposerProfile(seed),
    works,
  };
}

export function getMockWorkDetail(
  workId: string,
  scale: ClassicalGoldbergScale
): ClassicalWorkDetailResponse | null {
  const seed = WORK_SEEDS[workId];
  if (!seed) return null;

  const work: ClassicalWorkHeader = {
    work_id: seed.work_id,
    composer_artist_id: seed.composer_artist_id,
    composer_display_name: seed.composer_display_name,
    composer_canonical_name: seed.composer_canonical_name,
    title: seed.title,
    original_title: seed.original_title,
    nickname: seed.nickname,
    catalogue_system: seed.catalogue_system,
    catalogue_number: seed.catalogue_number,
    work_form: seed.work_form,
    key_signature: seed.key_signature,
    composition_year_text: seed.composition_year_text,
  };

  if (workId === "w-bwv988") {
    return { work, recordings: buildMockGoldbergRecordings(scale) };
  }
  if (workId === "w-op125") {
    return { work, recordings: SYM9_RECORDINGS };
  }
  return { work, recordings: [] };
}

export function buildMockSearchIndex(
  dataset: ClassicalDatasetMode,
  scale: ClassicalGoldbergScale
): ClassicalSearchIndexResponse {
  const pool =
    dataset === "sparse"
      ? ALL_COMPOSERS.filter((c) => SPARSE_COMPOSER_IDS.has(c.artist_id))
      : ALL_COMPOSERS;

  const composers: ClassicalSearchComposer[] = pool.map((c) => ({
    artist_id: c.artist_id,
    canonical_name: c.canonical_name,
    display_name: c.display_name,
    era: c.era,
    aliases: c.aliases,
  }));

  const allowedComposerIds = new Set(pool.map((c) => c.artist_id));
  const works: ClassicalSearchWork[] = Object.values(WORK_SEEDS)
    .filter((w) => allowedComposerIds.has(w.composer_artist_id))
    .map((w) => ({
      work_id: w.work_id,
      composer_artist_id: w.composer_artist_id,
      composer_display_name: w.composer_display_name,
      title: w.title,
      original_title: w.original_title,
      nickname: w.nickname,
      catalogue_system: w.catalogue_system,
      catalogue_number: w.catalogue_number,
      aliases: w.aliases,
    }));

  const releases: ClassicalSearchRelease[] = [];
  const notes: ClassicalSearchNote[] = [];
  const perfMap = new Map<
    string,
    {
      artist_id: string | null;
      name: string;
      roles: Set<PerformerRole>;
      recIds: Set<string>;
      primaryYear: number;
      primaryWorkId: string;
      primaryRecId: string;
    }
  >();

  const ingestWork = (workId: string, recordings: ClassicalRecording[]) => {
    const workTitle = WORK_SEEDS[workId]?.title ?? workId;
    for (const rec of recordings) {
      const year = rec.recording_year_start ?? -1;
      for (const p of rec.performers) {
        const key = p.artist_id ? `id:${p.artist_id}` : `name:${p.name.toLowerCase()}`;
        let agg = perfMap.get(key);
        if (!agg) {
          agg = {
            artist_id: p.artist_id,
            name: p.name,
            roles: new Set<PerformerRole>(),
            recIds: new Set<string>(),
            primaryYear: year,
            primaryWorkId: workId,
            primaryRecId: rec.recording_id,
          };
          perfMap.set(key, agg);
        }
        agg.roles.add(p.role);
        agg.recIds.add(rec.recording_id);
        if (year >= agg.primaryYear) {
          agg.primaryYear = year;
          agg.primaryWorkId = workId;
          agg.primaryRecId = rec.recording_id;
        }
      }
      if (rec.personal_note) {
        notes.push({
          scope: "recording",
          snippet: rec.personal_note,
          work_id: workId,
          work_title: workTitle,
          recording_id: rec.recording_id,
          release_id: null,
          item_id: null,
        });
      }
      for (const rel of rec.releases) {
        releases.push({
          release_id: rel.release_id,
          catalog_number: rel.catalog_number,
          label: rel.label,
          title: rel.title,
          release_year: rel.release_year,
          is_box_set: rel.is_box_set,
          work_id: workId,
          recording_id: rec.recording_id,
        });
        for (const it of rel.items) {
          if (it.notes) {
            notes.push({
              scope: "item",
              snippet: it.notes,
              work_id: workId,
              work_title: workTitle,
              recording_id: rec.recording_id,
              release_id: rel.release_id,
              item_id: it.id,
            });
          }
        }
      }
    }
  };

  ingestWork("w-bwv988", buildMockGoldbergRecordings(scale));
  ingestWork("w-op125", SYM9_RECORDINGS);

  const performers: ClassicalSearchPerformer[] = Array.from(perfMap.values()).map(
    (agg) => ({
      artist_id: agg.artist_id,
      name: agg.name,
      roles: Array.from(agg.roles),
      aliases: PERFORMER_ALIASES[agg.name] ?? [],
      recording_count: agg.recIds.size,
      primary_work_id: agg.primaryWorkId,
      primary_recording_id: agg.primaryRecId,
    })
  );

  return { works, composers, performers, releases, notes };
}
