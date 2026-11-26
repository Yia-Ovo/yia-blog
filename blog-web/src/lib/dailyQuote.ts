import type { Locale } from '../i18n'
import { chineseBookQuotes } from './chineseBookQuotes'
import { foreignBookQuotes } from './foreignBookQuotes'

export interface DailyQuote extends Record<Locale, string> {
  source?: { label: Record<Locale, string>; url: string; originalLocale?: Locale }
}

/** 本站原创与有明确出处的短书摘；跨出原文语言时使用本站译文。 */
export const dailyQuotes: readonly DailyQuote[] = [
  { 'zh-CN': '把今天写成一小步，明天便有了来处。', en: 'Take one small step today, and tomorrow will have a place to begin.', ja: '今日を小さな一歩にすれば、明日の出発点になる。', vi: 'Đi một bước nhỏ hôm nay, ngày mai sẽ có nơi để bắt đầu.' },
  { 'zh-CN': '偶尔慢下来，也是在认真经过生活。', en: 'Slowing down can be a way of paying attention to life.', ja: 'ときには歩みを緩めることも、暮らしを大切にする方法だ。', vi: 'Đôi khi chậm lại cũng là cách để sống thật trọn vẹn.' },
  { 'zh-CN': '留一点空白，新的故事才有地方落笔。', en: 'Leave a little space for a new story to begin.', ja: '少し余白を残そう。新しい物語を書き始められるように。', vi: 'Hãy chừa một chút khoảng trống để câu chuyện mới có chỗ bắt đầu.' },
  { 'zh-CN': '不必一次走很远，记得继续就好。', en: 'You do not have to go far all at once. Just keep going.', ja: '一度に遠くまで行かなくていい。また歩き出せれば、それでいい。', vi: 'Không cần đi thật xa trong một lần. Cứ tiếp tục là được.' },
  { 'zh-CN': '认真做过的小事，会在某天接住你。', en: 'The small things you do with care may one day support you.', ja: '心を込めた小さなことが、いつか自分を支えてくれる。', vi: 'Những việc nhỏ bạn làm bằng cả tấm lòng có thể sẽ nâng đỡ bạn một ngày nào đó.' },
  { 'zh-CN': '窗外有天气，心里也可以有自己的晴天。', en: 'Whatever the weather outside, there can be a little sunshine within.', ja: '窓の外がどんな天気でも、心には自分だけの晴れ間があっていい。', vi: 'Dù ngoài trời thế nào, trong lòng vẫn có thể có một khoảng nắng riêng.' },
  { 'zh-CN': '答案还没出现的时候，先照顾好提问的人。', en: 'While waiting for an answer, take care of the person asking.', ja: '答えがまだ見つからないときは、問い続ける自分をいたわろう。', vi: 'Khi câu trả lời chưa đến, hãy chăm sóc người đang đặt câu hỏi trước đã.' },
  { 'zh-CN': '热爱不一定响亮，也可以是每天多做一点。', en: 'Passion can be quiet: doing a little more each day.', ja: '好きな気持ちは、大きな声でなくてもいい。毎日少し続けることでも伝わる。', vi: 'Đam mê không cần ồn ào; đôi khi chỉ là làm thêm một chút mỗi ngày.' },
  { 'zh-CN': '把好奇留住，平常的路也会有新风景。', en: 'Stay curious, and familiar roads may offer new views.', ja: '好奇心を忘れなければ、いつもの道にも新しい景色が見つかる。', vi: 'Giữ lấy sự tò mò, con đường quen cũng sẽ có những cảnh sắc mới.' },
  { 'zh-CN': '休息不是把故事合上，只是换一口气再读。', en: 'Rest does not close the story. It gives you a breath before the next page.', ja: '休むことは物語を閉じることではない。次のページの前に、ひと息つくだけ。', vi: 'Nghỉ ngơi không phải là khép lại câu chuyện, chỉ là lấy hơi trước trang tiếp theo.' },
  { 'zh-CN': '今天没解决的事，不必变成今晚对自己的苛责。', en: 'What remains unfinished today need not become a reason to be harsh on yourself tonight.', ja: '今日できなかったことを、今夜の自分を責める理由にしなくていい。', vi: 'Những việc chưa xong hôm nay không cần trở thành lý do để trách mình tối nay.' },
  { 'zh-CN': '给普通的一天留个记号，它也曾独一无二。', en: 'Leave a small mark on an ordinary day. It, too, will happen only once.', ja: '何気ない一日にも、小さな印を残そう。その日も一度きりだから。', vi: 'Hãy để lại một dấu nhỏ cho một ngày bình thường. Ngày ấy cũng chỉ đến một lần.' },
  {
    'zh-CN': '花开了，就像花睡醒了似的。',
    en: 'The flowers opened, as if they had just woken from sleep.',
    ja: '花が咲くと、花が眠りから目覚めたようだった。',
    vi: 'Hoa nở, như thể hoa vừa tỉnh giấc.',
    source: { label: { 'zh-CN': '萧红《呼兰河传》第三章', en: 'Xiao Hong · Tales of Hulan River, Chapter 3', ja: '蕭紅『呼蘭河伝』第三章', vi: 'Tiêu Hồng · Hô Lan Hà truyện, chương 3' }, url: 'https://zh.wikisource.org/wiki/呼蘭河傳/第三章' },
  },
  {
    'zh-CN': '有好茶喝，会喝好茶，是一种“清福”。',
    en: 'To have good tea, and to know how to savour it, is a quiet blessing.',
    ja: 'よいお茶があり、その味わい方を知っていることは、静かな幸せだ。',
    vi: 'Có trà ngon để uống, biết thưởng thức trà ngon, ấy là một thứ phúc thanh nhàn.',
    source: { label: { 'zh-CN': '鲁迅《准风月谈·喝茶》', en: 'Lu Xun · On Drinking Tea', ja: '魯迅『准風月談・茶を飲む』', vi: 'Lỗ Tấn · Uống trà' }, url: 'https://zh.wikisource.org/wiki/喝茶' },
  },
  {
    'zh-CN': '撑定了长篙，小驻在波心，波心里看闲适的鱼群——',
    en: 'I plant the long pole and pause among the ripples, watching the fish at ease below—',
    ja: '長い竿を立て、波のまん中にしばし留まり、のんびり泳ぐ魚たちを眺める——',
    vi: 'Chống vững cây sào dài, dừng giữa lòng sóng, ngắm đàn cá thảnh thơi bên dưới—',
    source: { label: { 'zh-CN': '徐志摩《沙扬娜拉》第八节', en: 'Xu Zhimo · Sayonara, section 8', ja: '徐志摩『サヨナラ』第八節', vi: 'Từ Chí Ma · Sayonara, phần 8' }, url: 'https://zh.wikisource.org/wiki/沙揚娜拉' },
  },
  {
    'zh-CN': '这飘忽的途程也就是个——也就是个美丽美丽的梦。',
    en: 'This drifting journey is also a dream—a beautiful, beautiful dream.',
    ja: 'この漂う旅路もまた——美しい、美しい夢なのだ。',
    vi: 'Hành trình bồng bềnh này cũng là một giấc mơ—một giấc mơ đẹp, thật đẹp.',
    source: { label: { 'zh-CN': '林徽因《莲灯》', en: 'Lin Huiyin · Lotus Lamp', ja: '林徽因『蓮灯』', vi: 'Lâm Huy Nhân · Đèn sen' }, url: 'https://zh.wikisource.org/wiki/蓮燈' },
  },
  {
    'zh-CN': '诗人对宇宙人生，须入乎其内，又须出乎其外。',
    en: 'A poet must enter deeply into the universe and human life, and also step outside them.',
    ja: '詩人は宇宙と人生の内に深く入り、またその外へ出なければならない。',
    vi: 'Nhà thơ phải đi sâu vào vũ trụ và đời người, rồi cũng phải bước ra ngoài để nhìn.',
    source: { label: { 'zh-CN': '王国维《人间词话》', en: 'Wang Guowei · Renjian Cihua', ja: '王国維『人間詞話』', vi: 'Vương Quốc Duy · Nhân gian từ thoại' }, url: 'https://zh.wikisource.org/wiki/人間詞話' },
  },
  {
    'zh-CN': '湖上影子，惟长堤一痕，湖心亭一点，与余舟一芥，舟中人两三粒而已。',
    en: 'On the lake, only a trace of causeway, a dot of pavilion, my boat a tiny seed, and two or three specks of people within.',
    ja: '湖上の影は、堤の一筋、湖心亭の一点、私の舟のひとかけら、舟の中の二、三粒の人影だけだった。',
    vi: 'Bóng trên hồ chỉ còn một nét đê dài, một chấm đình Hồ Tâm, chiếc thuyền như hạt nhỏ và đôi ba hạt người bên trong.',
    source: { label: { 'zh-CN': '张岱《陶庵梦忆·湖心亭看雪》', en: 'Zhang Dai · Watching Snow at the Lake Pavilion', ja: '張岱『陶庵夢憶・湖心亭にて雪を見る』', vi: 'Trương Đại · Ngắm tuyết ở đình Hồ Tâm' }, url: 'https://zh.wikisource.org/wiki/湖心亭看雪' },
  },
  {
    'zh-CN': '风烟俱净，天山共色，从流飘荡，任意东西。',
    en: 'Wind and mist clear away; sky and hills share one colour. I drift with the current, freely east or west.',
    ja: '風も霞も晴れ、空と山はひとつの色。流れに身を任せ、東へも西へも漂う。',
    vi: 'Gió và sương đều tan, trời núi cùng một sắc; theo dòng trôi nhẹ, tùy ý đông hay tây.',
    source: { label: { 'zh-CN': '吴均《与宋元思书》', en: 'Wu Jun · Letter to Song Yuansi', ja: '呉均『宋元思への手紙』', vi: 'Ngô Quân · Thư gửi Tống Nguyên Tư' }, url: 'https://zh.wikisource.org/wiki/與宋元思書' },
  },
  {
    'zh-CN': '那么，人要做有用的人，不要做伟大、体面的人了。',
    en: 'Then a person should be useful, rather than merely great and respectable.',
    ja: 'それなら、人は偉く立派に見える人より、役に立つ人になるべきなのですね。',
    vi: 'Vậy thì con người nên sống có ích, thay vì chỉ vĩ đại và vẻ vang bên ngoài.',
    source: { label: { 'zh-CN': '许地山《落花生》', en: 'Xu Dishan · Peanuts', ja: '許地山『落花生』', vi: 'Hứa Địa Sơn · Lạc' }, url: 'https://zh.wikisource.org/wiki/落花生' },
  },
  {
    'zh-CN': '（春天，堤上繁花如锦障，嫩柳枝折断有奇异的芬芳）',
    en: '(In spring, flowers cover the embankment like brocade; a broken young willow twig gives off a curious fragrance.)',
    ja: '（春には堤の花が錦の幕のように咲き、折れた若い柳の枝から不思議な香りがする）',
    vi: '(Mùa xuân, hoa trên đê như màn gấm; cành liễu non gãy tỏa một mùi hương lạ.)',
    source: { label: { 'zh-CN': '戴望舒《我用残损的手掌》', en: 'Dai Wangshu · With My Wounded Hand', ja: '戴望舒『傷ついた手のひらで』', vi: 'Đới Vọng Thư · Tôi dùng bàn tay thương tổn' }, url: 'https://zh.wikisource.org/wiki/我用殘損的手掌' },
  },
  {
    'zh-CN': '生处景长静，看来情尽闲。',
    en: 'Where moss grows, the scene is always still; looking at it, the heart is wholly at ease.',
    ja: '苔の生える場所はいつも静かで、眺める心もすっかりくつろぐ。',
    vi: 'Nơi rêu mọc, cảnh luôn yên tĩnh; ngắm nhìn, lòng cũng thảnh thơi.',
    source: { label: { 'zh-CN': '李咸用《苔》', en: 'Li Xianyong · Moss', ja: '李咸用『苔』', vi: 'Lý Hàm Dụng · Rêu' }, url: 'https://zh.wikisource.org/wiki/苔' },
  },
  {
    'zh-CN': '云无心以出岫，鸟倦飞而知还。',
    en: 'Clouds drift from the peaks without a thought; birds tired of flying know their way home.',
    ja: '雲は心なく峰を離れ、飛び疲れた鳥は帰ることを知っている。',
    vi: 'Mây vô tâm rời núi, chim bay mỏi biết đường về.',
    source: { label: { 'zh-CN': '陶渊明《归去来辞》', en: 'Tao Yuanming · Returning Home', ja: '陶淵明『帰去来の辞』', vi: 'Đào Uyên Minh · Quy khứ lai từ' }, url: 'https://zh.wikisource.org/wiki/歸去來辭並序' },
  },
  {
    'zh-CN': '自在飞花轻似梦，无边丝雨细如愁。',
    en: 'Freely drifting petals are light as dreams; endless threads of rain are fine as sorrow.',
    ja: '自由に舞う花びらは夢のように軽く、果てしない細雨は愁いのように繊細だ。',
    vi: 'Hoa bay tự tại nhẹ như mộng, mưa tơ vô tận mảnh như sầu.',
    source: { label: { 'zh-CN': '秦观《浣溪沙》（《人间词话》引）', en: 'Qin Guan · Huanxisha (quoted in Renjian Cihua)', ja: '秦観「浣渓沙」（『人間詞話』所引）', vi: 'Tần Quán · Hoán Khê Sa (dẫn trong Nhân gian từ thoại)' }, url: 'https://zh.wikisource.org/wiki/人間詞話' },
  },
  {
    'zh-CN': '山气日夕佳，飞鸟相与还。',
    en: 'The hills are lovely in the evening air; birds return home together.',
    ja: '夕暮れの山の気配は美しく、鳥たちは連れ立って帰っていく。',
    vi: 'Khí núi đẹp khi chiều xuống, chim cùng nhau bay về.',
    source: { label: { 'zh-CN': '陶渊明《饮酒·其五》（《人间词话》引）', en: 'Tao Yuanming · Drinking Wine, No. 5 (quoted in Renjian Cihua)', ja: '陶淵明「飲酒・其五」（『人間詞話』所引）', vi: 'Đào Uyên Minh · Ẩm tửu, bài 5 (dẫn trong Nhân gian từ thoại)' }, url: 'https://zh.wikisource.org/wiki/人間詞話' },
  },
  {
    'zh-CN': '细雨鱼儿出，微风燕子斜。',
    en: 'In the fine rain, fish rise to the surface; in the light breeze, swallows tilt in flight.',
    ja: '細雨に魚は水面へ現れ、そよ風に燕は斜めに飛ぶ。',
    vi: 'Mưa nhỏ, cá nổi lên; gió nhẹ, én nghiêng cánh bay.',
    source: { label: { 'zh-CN': '杜甫《水槛遣心·其一》（《人间词话》引）', en: 'Du Fu · By the Waterside, No. 1 (quoted in Renjian Cihua)', ja: '杜甫「水檻遣心・其一」（『人間詞話』所引）', vi: 'Đỗ Phủ · Thủy hạm khiển tâm, bài 1 (dẫn trong Nhân gian từ thoại)' }, url: 'https://zh.wikisource.org/wiki/人間詞話' },
  },
  {
    'zh-CN': '微云淡河汉，疏雨滴梧桐。',
    en: 'Thin clouds pale the Milky Way; sparse raindrops fall upon the parasol trees.',
    ja: '薄雲が天の川を淡くし、まばらな雨が梧桐に滴る。',
    vi: 'Mây mỏng làm nhạt Ngân Hà, mưa thưa nhỏ xuống ngô đồng.',
    source: { label: { 'zh-CN': '孟浩然佚句（《人间词话》引）', en: 'Meng Haoran · Surviving lines (quoted in Renjian Cihua)', ja: '孟浩然・逸句（『人間詞話』所引）', vi: 'Mạnh Hạo Nhiên · Câu thơ còn lưu (dẫn trong Nhân gian từ thoại)' }, url: 'https://zh.wikisource.org/wiki/人間詞話' },
  },
  {
    'zh-CN': '池塘生春草，园柳变鸣禽。',
    en: 'Spring grass grows by the pond; among the garden willows, the birdsong changes.',
    ja: '池のほとりに春草が芽生え、庭の柳では鳥の声が移り変わる。',
    vi: 'Cỏ xuân mọc bên ao, trong liễu vườn tiếng chim đổi khác.',
    source: { label: { 'zh-CN': '谢灵运《登池上楼》（《人间词话》引）', en: 'Xie Lingyun · Climbing the Pavilion by the Pond (quoted in Renjian Cihua)', ja: '謝霊運「池上楼に登る」（『人間詞話』所引）', vi: 'Tạ Linh Vận · Đăng trì thượng lâu (dẫn trong Nhân gian từ thoại)' }, url: 'https://zh.wikisource.org/wiki/人間詞話' },
  },
  {
    'zh-CN': '闲梦江南梅熟日，夜船吹笛雨潇潇。',
    en: 'In an idle dream of Jiangnan when plums ripen, a flute sounds from a night boat through the softly falling rain.',
    ja: '梅の熟す江南をのんびり夢に見る。夜の舟に笛が響き、雨はしとしと降る。',
    vi: 'Mơ nhàn về Giang Nam mùa mơ chín, thuyền đêm vang tiếng sáo giữa mưa rì rào.',
    source: { label: { 'zh-CN': '皇甫松《忆江南》（《人间词话》引）', en: 'Huangfu Song · Remembering Jiangnan (quoted in Renjian Cihua)', ja: '皇甫松「憶江南」（『人間詞話』所引）', vi: 'Hoàng Phủ Tùng · Ức Giang Nam (dẫn trong Nhân gian từ thoại)' }, url: 'https://zh.wikisource.org/wiki/人間詞話' },
  },
  {
    'zh-CN': '雨后却斜阳，杏花零落香。',
    en: 'After the rain, the late sun returns; fallen apricot blossoms leave their fragrance.',
    ja: '雨のあとに夕日が戻り、散った杏の花は香りを残す。',
    vi: 'Sau mưa lại có nắng chiều, hoa mơ rơi vẫn lưu hương.',
    source: { label: { 'zh-CN': '温庭筠《菩萨蛮》（《人间词话》引）', en: 'Wen Tingyun · Pusaman (quoted in Renjian Cihua)', ja: '温庭筠「菩薩蛮」（『人間詞話』所引）', vi: 'Ôn Đình Quân · Bồ Tát Man (dẫn trong Nhân gian từ thoại)' }, url: 'https://zh.wikisource.org/wiki/人間詞話' },
  },
  ...chineseBookQuotes,
  ...foreignBookQuotes,
]

export function localDateKey(date: Date): string {
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}

/** 用本地日历日计算序号，避免夏令时让相邻日期重复或跳过。 */
export function dailyQuoteIndex(date: Date, offset = 0): number {
  const day = Math.floor(Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()) / 86_400_000)
  return ((day + offset) % dailyQuotes.length + dailyQuotes.length) % dailyQuotes.length
}

export function nextLocalMidnightDelay(date: Date): number {
  const midnight = new Date(date)
  midnight.setHours(24, 0, 0, 0)
  return midnight.getTime() - date.getTime()
}
