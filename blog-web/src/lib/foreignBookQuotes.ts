import type { DailyQuote } from './dailyQuote'

// 英文按 Gutenberg 公开原文整理，仅合并换行；其他语言为本站译文。
const sources = {
  "walden": {
    "label": {
      "zh-CN": "梭罗《瓦尔登湖》",
      "en": "Henry David Thoreau · Walden",
      "ja": "ソロー『ウォールデン 森の生活』",
      "vi": "Henry David Thoreau · Walden"
    },
    "url": "https://www.gutenberg.org/ebooks/205",
    "originalLocale": "en"
  },
  "nature": {
    "label": {
      "zh-CN": "爱默生《自然》",
      "en": "Ralph Waldo Emerson · Nature",
      "ja": "エマソン『自然』",
      "vi": "Ralph Waldo Emerson · Thiên nhiên"
    },
    "url": "https://www.gutenberg.org/ebooks/29433",
    "originalLocale": "en"
  },
  "sierra": {
    "label": {
      "zh-CN": "约翰·缪尔《我在山间的第一个夏天》",
      "en": "John Muir · My First Summer in the Sierra",
      "ja": "ジョン・ミューア『シエラの最初の夏』",
      "vi": "John Muir · Mùa hè đầu tiên ở Sierra"
    },
    "url": "https://www.gutenberg.org/ebooks/32540",
    "originalLocale": "en"
  },
  "california": {
    "label": {
      "zh-CN": "约翰·缪尔《加利福尼亚群山》",
      "en": "John Muir · The Mountains of California",
      "ja": "ジョン・ミューア『カリフォルニアの山々』",
      "vi": "John Muir · Núi non California"
    },
    "url": "https://www.gutenberg.org/ebooks/10012",
    "originalLocale": "en"
  },
  "inland": {
    "label": {
      "zh-CN": "史蒂文森《内河航行》",
      "en": "Robert Louis Stevenson · An Inland Voyage",
      "ja": "スティーヴンソン『内陸の旅』",
      "vi": "Robert Louis Stevenson · Hành trình đường sông"
    },
    "url": "https://www.gutenberg.org/ebooks/534",
    "originalLocale": "en"
  },
  "donkey": {
    "label": {
      "zh-CN": "史蒂文森《驴行记》",
      "en": "Robert Louis Stevenson · Travels with a Donkey",
      "ja": "スティーヴンソン『驢馬との旅』",
      "vi": "Robert Louis Stevenson · Du hành cùng một chú lừa"
    },
    "url": "https://www.gutenberg.org/ebooks/535",
    "originalLocale": "en"
  },
  "phantastes": {
    "label": {
      "zh-CN": "乔治·麦克唐纳《幻境》",
      "en": "George MacDonald · Phantastes",
      "ja": "ジョージ・マクドナルド『ファンタステス』",
      "vi": "George MacDonald · Phantastes"
    },
    "url": "https://www.gutenberg.org/ebooks/325",
    "originalLocale": "en"
  }
} satisfies Record<string, NonNullable<DailyQuote['source']>>

const rows = [
  [
    "walden",
    "每个清晨都愉快地邀我生活得像自然本身一样简单，也可以说，一样纯真。",
    "Every morning was a cheerful invitation to make my life of equal simplicity, and I may say innocence, with Nature herself.",
    "毎朝、自然そのものと同じくらい簡素に、そして無垢に生きるよう、私は明るく招かれていた。",
    "Mỗi buổi sáng là một lời mời vui tươi để tôi sống giản dị như chính thiên nhiên, và có thể nói, cũng hồn nhiên như thế."
  ],
  [
    "walden",
    "改变一天的品质，这是最高的艺术。",
    "To affect the quality of the day, that is the highest of arts.",
    "一日の質を変えること、それこそが最も高い芸術だ。",
    "Làm thay đổi phẩm chất của một ngày, đó là nghệ thuật cao nhất."
  ],
  [
    "walden",
    "书籍是世界珍藏的财富，是一代代人和各个民族应当继承的遗产。",
    "Books are the treasured wealth of the world and the fit inheritance of generations and nations.",
    "本は世界が大切に蓄えてきた富であり、世代から世代へ、国々へと受け継がれるべき遺産だ。",
    "Sách là kho báu được thế giới gìn giữ, là di sản xứng đáng của các thế hệ và các dân tộc."
  ],
  [
    "walden",
    "多少人读了一本书，便从此开启了人生的新时期。",
    "How many a man has dated a new era in his life from the reading of a book.",
    "一冊の本を読むことをきっかけに、人生の新しい時代を始めた人が、どれほどいることか。",
    "Biết bao người đã lấy việc đọc một cuốn sách làm mốc mở ra một thời kỳ mới trong đời mình."
  ],
  [
    "walden",
    "那些时光里，我像夜里的玉米一样生长；那比任何双手的劳作都更有益。",
    "I grew in those seasons like corn in the night, and they were far better than any work of the hands would have been.",
    "あの時間の中で、私は夜のとうもろこしのように成長した。それは、どんな手仕事よりもはるかによいものだった。",
    "Trong những khoảng thời gian ấy, tôi lớn lên như ngô trong đêm, và chúng quý hơn nhiều so với bất kỳ công việc chân tay nào."
  ],
  [
    "walden",
    "我从未找到像独处这样合得来的伙伴。",
    "I never found the companion that was so companionable as solitude.",
    "ひとりでいることほど気の合う仲間を、私は見つけたことがない。",
    "Tôi chưa từng tìm thấy người bạn nào đồng điệu bằng sự cô tịch."
  ],
  [
    "walden",
    "我屋里有三把椅子：一把供独处，两把为友情，三把待众人。",
    "I had three chairs in my house; one for solitude, two for friendship, three for society.",
    "家には椅子が三脚あった。一脚はひとりでいるため、二脚は友情のため、三脚は人々との交わりのため。",
    "Trong nhà tôi có ba chiếc ghế: một cho sự cô tịch, hai cho tình bạn, ba cho sự giao tiếp."
  ],
  [
    "walden",
    "我日常生活真正的收获，像晨昏的色彩一样无形而难以言说。",
    "The true harvest of my daily life is somewhat as intangible and indescribable as the tints of morning or evening.",
    "日々の暮らしの本当の収穫は、朝や夕暮れの色合いのように、形をとらえがたく、言葉にもできない。",
    "Thành quả thực sự của đời sống hằng ngày của tôi cũng khó nắm bắt và khó diễn tả như sắc màu của buổi sớm hay chiều tà."
  ],
  [
    "walden",
    "宇宙比我们对它的看法更加广阔。",
    "The universe is wider than our views of it.",
    "宇宙は、私たちが抱く宇宙像よりも広い。",
    "Vũ trụ rộng lớn hơn cách chúng ta nhìn về nó."
  ],
  [
    "walden",
    "晨风永远吹拂，创造的诗篇从未间断；只是能听见它的耳朵太少。",
    "The morning wind forever blows, the poem of creation is uninterrupted; but few are the ears that hear it.",
    "朝の風はいつまでも吹き、創造の詩は途切れない。だが、それを聞く耳は少ない。",
    "Gió ban mai mãi thổi, bài thơ của sự tạo thành không hề ngừng; nhưng ít đôi tai nghe được nó."
  ],
  [
    "nature",
    "一个人若想独处，就让他仰望星辰吧。",
    "But if a man would be alone, let him look at the stars.",
    "ひとりになりたいのなら、星を見上げればよい。",
    "Nếu một người muốn ở một mình, hãy để người ấy nhìn lên các vì sao."
  ],
  [
    "nature",
    "对睿智的心灵而言，自然从来不是玩物。",
    "Nature never became a toy to a wise spirit.",
    "賢い心にとって、自然が玩具になることはなかった。",
    "Thiên nhiên chưa bao giờ trở thành một món đồ chơi đối với một tâm hồn sáng suốt."
  ],
  [
    "nature",
    "太阳只照亮成人的眼睛，却照进孩子的眼睛和心里。",
    "The sun illuminates only the eye of the man, but shines into the eye and the heart of the child.",
    "太陽は大人の目だけを照らすが、子どもの目と心の中には光を注ぐ。",
    "Mặt trời chỉ soi sáng đôi mắt người lớn, nhưng chiếu vào cả đôi mắt lẫn trái tim của trẻ nhỏ."
  ],
  [
    "nature",
    "在树林里，我们重新找回理性与信仰。",
    "In the woods, we return to reason and faith.",
    "森の中で、私たちは理性と信仰を取り戻す。",
    "Trong rừng, chúng ta trở về với lý trí và niềm tin."
  ],
  [
    "nature",
    "在静谧的风景里，尤其在远处的地平线上，人看见与自身天性同样美好的东西。",
    "In the tranquil landscape, and especially in the distant line of the horizon, man beholds somewhat as beautiful as his own nature.",
    "静かな風景の中、とりわけ遠い地平線に、人は自分自身の本性と同じほど美しいものを見る。",
    "Trong cảnh vật yên bình, nhất là đường chân trời xa, con người thấy một điều đẹp đẽ như chính bản tính của mình."
  ],
  [
    "nature",
    "自然总是披着心灵的色彩。",
    "Nature always wears the colors of the spirit.",
    "自然はいつも、心の色をまとっている。",
    "Thiên nhiên luôn khoác lên những sắc màu của tâm hồn."
  ],
  [
    "nature",
    "只要能看得足够远，我们就不会疲倦。",
    "We are never tired, so long as we can see far enough.",
    "十分に遠くまで見渡せるかぎり、私たちは疲れない。",
    "Chừng nào còn nhìn được đủ xa, chúng ta không bao giờ thấy mệt."
  ],
  [
    "nature",
    "细长的云带像鱼儿，浮游在绯红的光海里。",
    "The long slender bars of cloud float like fishes in the sea of crimson light.",
    "細長い雲の帯が、深紅の光の海に浮かぶ魚のように漂う。",
    "Những dải mây dài và mảnh trôi như cá trong biển ánh sáng đỏ thắm."
  ],
  [
    "nature",
    "鸟与昆虫像守时的植物一样相继出现，一年为它们全都留着位置。",
    "The tribes of birds and insects, like the plants punctual to their time, follow each other, and the year has room for all.",
    "鳥や虫の群れは、時を守る植物と同じように順々に現れ、一年にはそのすべてを迎える余地がある。",
    "Các loài chim và côn trùng nối nhau xuất hiện, đúng mùa như cây cỏ, và một năm có chỗ cho tất cả."
  ],
  [
    "nature",
    "河流的确是一场长久的欢宴，每个月都添上新的装饰。",
    "Indeed the river is a perpetual gala, and boasts each month a new ornament.",
    "川はまさに絶え間ない祝祭であり、毎月、新しい飾りを見せてくれる。",
    "Quả thực, dòng sông là một hội vui không dứt, mỗi tháng lại có thêm một nét trang hoàng mới."
  ],
  [
    "sierra",
    "我们如今身在山中，山也在我们体内，点燃热情，撼动每根神经，充满每个毛孔和细胞。",
    "We are now in the mountains and they are in us, kindling enthusiasm, making every nerve quiver, filling every pore and cell of us.",
    "私たちは今、山の中にいる。そして山も私たちの中にあり、情熱を灯し、すべての神経を震わせ、毛穴や細胞の一つひとつを満たしている。",
    "Giờ chúng tôi ở trong núi, và núi cũng ở trong chúng tôi, khơi lên nhiệt tình, làm rung mọi dây thần kinh, tràn đầy từng lỗ chân lông và tế bào."
  ],
  [
    "sierra",
    "整片山野都显出造型的匠心，像人类最杰出的雕塑。",
    "The whole landscape showed design, like man’s noblest sculptures.",
    "風景全体に構想が感じられ、人の手になる最も優れた彫刻のようだった。",
    "Toàn bộ cảnh quan cho thấy một sự sắp đặt, như những tác phẩm điêu khắc cao quý nhất của con người."
  ],
  [
    "sierra",
    "这美丽的花，值得忍饥忍痛跋涉无尽的路来看。在这样壮美的山野中找到它后，整个世界似乎更富足了。",
    "A lovely flower, worth going hungry and footsore endless miles to see. The whole world seems richer now that I have found this plant in so noble a landscape.",
    "空腹と足の痛みをこらえ、果てしない道を歩いてでも見に来る価値のある、美しい花だ。これほど雄大な風景の中でこの植物を見つけた今、世界全体がいっそう豊かに思える。",
    "Một bông hoa đẹp, đáng để vượt bao dặm đường, chịu đói và đau chân chỉ để được ngắm nhìn. Cả thế giới dường như phong phú hơn khi tôi tìm thấy cây này giữa một khung cảnh hùng vĩ như thế."
  ],
  [
    "sierra",
    "这一整天真愉快：漫步、观景，浸在山间气息里，写生、记录、压花，呼吸清新空气，喝塔玛拉克溪水。",
    "Have greatly enjoyed all this huge day, sauntering and seeing, steeping in the mountain influences, sketching, noting, pressing flowers, drinking ozone and Tamarack water.",
    "この長い一日を大いに楽しんだ。ぶらぶら歩き、眺め、山の気配に浸り、スケッチし、書き留め、押し花を作り、清らかな空気とタマラックの水をたっぷり取り入れた。",
    "Tôi đã tận hưởng trọn ngày dài này: thong dong đi và ngắm, đắm mình trong ảnh hưởng của núi, phác họa, ghi chép, ép hoa, hít khí trời trong lành và uống nước Tamarack."
  ],
  [
    "sierra",
    "空气多么甜美清冽！每一次呼吸都是祝福。",
    "How sweet and keen the air! Every breath a blessing.",
    "空気はなんと甘く、澄みきっているのだろう。ひと息ひと息が恵みだ。",
    "Không khí ngọt ngào và thanh mát biết bao! Mỗi hơi thở là một phúc lành."
  ],
  [
    "sierra",
    "默塞德河的溪流都是出色的歌手，优胜美地则是主要支流会合的地方。",
    "All the Merced streams are wonderful singers, and Yosemite is the centre where the main tributaries meet.",
    "マーセドの流れはどれもすばらしい歌い手であり、ヨセミテは主な支流が集まる中心だ。",
    "Mọi dòng suối của sông Merced đều là những ca sĩ tuyệt vời, và Yosemite là nơi các nhánh chính gặp nhau."
  ],
  [
    "sierra",
    "鸟儿的家庭生活多么美好！难怪我们都爱它们。",
    "How beautiful the home life of birds! No wonder we all love them.",
    "鳥たちの家庭の暮らしは、なんと美しいのだろう。私たちがみな鳥を愛するのも当然だ。",
    "Đời sống gia đình của chim đẹp biết bao! Chẳng lạ gì khi tất cả chúng ta đều yêu chúng."
  ],
  [
    "sierra",
    "这里住着性情、模样、颜色各异的蜥蜴，看来和鸟儿、松鼠一样快活亲切。",
    "Lizards of every temper, style, and color dwell here, seemingly as happy and companionable as the birds and squirrels.",
    "ここにはさまざまな気質、姿、色のトカゲが暮らし、鳥やリスと同じくらい楽しげで、人なつこく見える。",
    "Ở đây có thằn lằn với đủ tính nết, dáng vẻ và màu sắc, dường như cũng vui vẻ và thân thiện như chim và sóc."
  ],
  [
    "california",
    "风带着旋律穿过高耸的树梢，到处都回响着鸟鸣与流水声。",
    "The winds flow in melody through their colossal spires, and they are vocal everywhere with the songs of birds and running water.",
    "風は巨大な梢を旋律となって流れ、森の至る所に鳥の歌と流れる水の音が響く。",
    "Gió lướt qua những ngọn cây cao vút thành giai điệu, và khắp nơi vang lên tiếng chim hót cùng tiếng nước chảy."
  ],
  [
    "california",
    "山的声音还在沉睡，风几乎没有拨动松针。",
    "The voices of the mountains were still asleep. The wind scarce stirred the pine-needles.",
    "山々の声はまだ眠っていた。風は松葉をほとんど揺らさなかった。",
    "Những tiếng nói của núi vẫn còn ngủ. Gió hầu như không lay động lá thông."
  ],
  [
    "california",
    "短暂的暮色褪去时，我生起明亮的火，泡一杯茶，躺下来休息，仰望星星。",
    "When the short twilight faded, I kindled a sunny fire, made a cup of tea, and lay down to rest and look at the stars.",
    "短い薄暮が消えると、私は明るい火をおこし、お茶を一杯いれ、横になって休みながら星を眺めた。",
    "Khi buổi chạng vạng ngắn ngủi tan đi, tôi nhóm một ngọn lửa sáng, pha một tách trà, rồi nằm xuống nghỉ và ngắm sao."
  ],
  [
    "california",
    "从未见光芒洒下如此明亮的光点，也从未见流水溅出如此洁白的泡沫。",
    "Never fell light in brighter spangles, never fell water in whiter foam.",
    "光がこれほど明るいきらめきとなって降ったことも、水がこれほど白い泡となって落ちたこともなかった。",
    "Chưa bao giờ ánh sáng rơi thành những đốm lấp lánh rực rỡ hơn, cũng chưa bao giờ nước đổ thành bọt trắng hơn."
  ],
  [
    "california",
    "这些美好绚烂的日子里，天空无云，风很轻，山野安静地休憩，处处静谧，动人得无法形容。",
    "During these blessed color-days no cloud darkens the sky, the winds are gentle, and the landscape rests, hushed everywhere, and indescribably impressive.",
    "色彩に恵まれたこの日々には、空を暗くする雲もなく、風は穏やかで、風景は至る所で静かに休み、言葉にできないほど心を打つ。",
    "Trong những ngày rực sắc màu tuyệt diệu ấy, chẳng có mây làm tối bầu trời; gió dịu nhẹ, cảnh vật nghỉ yên, khắp nơi lặng đi và đẹp đến khó tả."
  ],
  [
    "california",
    "鸟儿横穿峡谷时，偶尔在这里歇脚喝水，让深山的寂静也添了几分甜意。",
    "But the deep mountain silence is sweetened now and then by birds that stop here to rest and drink on their way across the cañon.",
    "だが、谷を渡る途中で休み、水を飲みに立ち寄る鳥たちが、深い山の静寂を時おり甘くしてくれる。",
    "Nhưng sự tĩnh lặng sâu trong núi thỉnh thoảng lại dịu ngọt hơn nhờ những con chim dừng chân nghỉ và uống nước trên đường băng qua hẻm núi."
  ],
  [
    "california",
    "多数歌鸟再欢快，歌声也会在漫长冬季沉寂；河乌却四季都歌唱，风暴中也不例外。",
    "The voices of most song-birds, however joyous, suffer a long winter eclipse; but the Ouzel sings on through all the seasons and every kind of storm.",
    "どんなに陽気な鳴き鳥も、多くは長い冬に声をひそめる。だがカワガラスは、どの季節にも、どんな嵐の中でも歌い続ける。",
    "Dù vui tươi đến đâu, tiếng hót của hầu hết các loài chim vẫn lắng đi suốt mùa đông dài; nhưng chim lội suối cứ hót qua mọi mùa và mọi cơn bão."
  ],
  [
    "inland",
    "船上想必有许多知足的人，因为这样的生活既是旅行，也是安居。",
    "There should be many contented spirits on board, for such a life is both to travel and to stay at home.",
    "船には満ち足りた心がたくさんあるはずだ。こうした暮らしは、旅をすることでもあり、家にいることでもあるのだから。",
    "Trên thuyền hẳn có nhiều tâm hồn mãn nguyện, vì sống như thế vừa là đi du hành, vừa là ở nhà."
  ],
  [
    "inland",
    "他可以午后在异国的运河岸边散步，然后回到自家的炉火旁吃晚饭。",
    "He may take his afternoon walk in some foreign country on the banks of the canal, and then come home to dinner at his own fireside.",
    "午後には異国の運河沿いを散歩し、それから自分の家の暖炉のそばへ戻って夕食をとることもできる。",
    "Buổi chiều, anh có thể đi dạo bên bờ kênh ở một xứ lạ, rồi trở về ăn tối bên bếp lửa của chính mình."
  ],
  [
    "inland",
    "知道自己喜欢什么，而非谦卑地附和世人告诉你该喜欢什么，便是让自己的心灵活着。",
    "To know what you prefer, instead of humbly saying Amen to what the world tells you you ought to prefer, is to have kept your soul alive.",
    "世間が好むべきだと言うものにおとなしく従うのではなく、自分の好みを知っていることは、魂を生かし続けることだ。",
    "Biết mình thích gì, thay vì khiêm nhường đồng ý với điều thế giới bảo mình nên thích, là giữ cho tâm hồn còn sống."
  ],
  [
    "inland",
    "没有什么像林地这样鲜活又安静；两个划独木舟经过的人，相比之下显得渺小而忙乱。",
    "There is nothing so much alive, and yet so quiet, as a woodland; and a pair of people, swinging past in canoes, feel very small and bustling by comparison.",
    "林ほど生き生きとして、しかも静かなものはない。カヌーで通り過ぎる二人は、それに比べると小さく、せわしなく感じられる。",
    "Không gì vừa sống động vừa yên tĩnh như rừng; hai người lướt qua trong những chiếc xuồng cảm thấy mình nhỏ bé và tất bật khi so với nó."
  ],
  [
    "inland",
    "在世间所有气味里，树木成林的芬芳最甜美，也最能使人振作。",
    "And surely of all smells in the world, the smell of many trees is the sweetest and most fortifying.",
    "世のあらゆる香りの中で、たくさんの木々の香りほど甘く、元気を与えてくれるものはない。",
    "Quả thực, trong mọi mùi hương trên đời, hương của nhiều cây tụ lại là ngọt ngào và làm người ta khỏe khoắn nhất."
  ],
  [
    "donkey",
    "对我而言，我旅行不是为了去哪里，而是为了行走。我是为旅行本身而旅行。",
    "For my part, I travel not to go anywhere, but to go. I travel for travel's sake.",
    "私としては、どこかへ行くためではなく、行くこと自体のために旅をする。旅そのもののために旅をするのだ。",
    "Về phần tôi, tôi đi không phải để đến một nơi nào, mà để đi. Tôi đi vì chính việc đi."
  ],
  [
    "donkey",
    "这辽阔而异样的安静里，有比音乐更好的东西；它像小河的声音或阳光的暖意，使人心生温和。",
    "There is something better than music in the wide unusual silence; and it disposes him to amiable thoughts, like the sound of a little river or the warmth of sunlight.",
    "この広く、ふだんとは違う静けさには、音楽よりよいものがある。小川の音や日差しの暖かさのように、人を穏やかな思いへ誘う。",
    "Trong sự im lặng rộng khắp và khác thường có điều gì còn hay hơn âm nhạc; nó gợi những ý nghĩ hiền hòa, như tiếng suối nhỏ hay hơi ấm nắng trời."
  ],
  [
    "donkey",
    "星星清晰、多彩，像宝石，却没有寒意。一抹淡淡的银雾便是银河。",
    "The stars were clear, coloured, and jewel-like, but not frosty. A faint silvery vapour stood for the Milky Way.",
    "星は澄んでいて、色を帯び、宝石のようだったが、冷たくはなかった。かすかな銀色のもやが天の川を形づくっていた。",
    "Những vì sao rõ nét, có màu, như ngọc, nhưng không lạnh lẽo. Một màn sương bạc mờ nhạt là dải Ngân Hà."
  ],
  [
    "donkey",
    "有一种陪伴，比独处还安静；若理解得当，那便是圆满的独处。",
    "For there is a fellowship more quiet even than solitude, and which, rightly understood, is solitude made perfect.",
    "ひとりでいるよりもさらに静かな交わりがある。正しく理解すれば、それは完成された孤独なのだ。",
    "Có một sự bầu bạn còn tĩnh lặng hơn cả cô tịch; hiểu cho đúng, đó chính là sự cô tịch trọn vẹn."
  ],
  [
    "donkey",
    "天色这样缓缓而美好地亮起来，一种庄重的喜悦占满了我的心。",
    "A solemn glee possessed my mind at this gradual and lovely coming in of day.",
    "夜が少しずつ美しく明けてゆくにつれ、厳かな喜びが私の心を満たした。",
    "Khi ngày dần lên một cách đẹp đẽ như thế, một niềm vui trang nghiêm tràn ngập tâm trí tôi."
  ],
  [
    "phantastes",
    "玫瑰，野玫瑰，到处都是！它们多得不只让空气芬芳，似乎还把空气染成了淡淡的玫瑰色。",
    "Roses, wild roses, everywhere! So plentiful were they, they not only perfumed the air, they seemed to dye it a faint rose-hue.",
    "バラ、野バラ、至る所にバラがあった。あまりに多く、空気を香らせるだけでなく、かすかなバラ色に染めているようだった。",
    "Hoa hồng, hồng dại, ở khắp nơi! Chúng nhiều đến mức không chỉ làm thơm không khí, mà dường như còn nhuộm nó một sắc hồng nhạt."
  ],
  [
    "phantastes",
    "当我转向镜子，最寻常的房间也成了诗里的房间。",
    "The commonest room is a room in a poem when I turn to the glass.",
    "鏡のほうを向くと、ごくありふれた部屋も詩の中の部屋になる。",
    "Khi tôi quay nhìn vào gương, căn phòng bình thường nhất cũng thành căn phòng trong một bài thơ."
  ],
  [
    "phantastes",
    "早晨和午后，我在周围的美景中漫游，或躺在开阔草坪的大树下，沉入甜美的白日梦。",
    "During the mornings and afternoons, I wandered about the lovely neighbourhood, or lay, lost in delicious day-dreams, beneath some mighty tree on the open lawn.",
    "朝と午後には、美しい周辺を歩き回ったり、開けた芝生の大きな木の下に横たわり、心地よい空想にふけったりした。",
    "Buổi sáng và buổi chiều, tôi lang thang quanh vùng xinh đẹp, hoặc nằm dưới một cây lớn trên bãi cỏ thoáng, đắm trong những mộng tưởng ngọt ngào."
  ],
  [
    "phantastes",
    "多少回从闷热的正午坐到黄昏，我留在那座宏伟的大厅里，埋入这些旧书，又从书中复生。",
    "From many a sultry noon till twilight, did I sit in that grand hall, buried and risen again in these old books.",
    "蒸し暑い正午から夕暮れまで、幾度もあの壮大な広間に座り、古い本に埋もれ、またそこからよみがえった。",
    "Biết bao lần từ trưa oi bức đến chạng vạng, tôi ngồi trong gian sảnh lớn ấy, vùi mình vào những cuốn sách cũ rồi sống lại trong chúng."
  ],
  [
    "phantastes",
    "我读了又读，直到午后的阴影渐浓；因为在森林深处，天总比开阔的地方暗得更早。",
    "I read on and on, till the shades of the afternoon began to deepen; for in the midst of the forest it gloomed earlier than in the open country.",
    "午後の影が深まるまで、私は読み続けた。森の中では、開けた場所よりも早く暗くなるからだ。",
    "Tôi cứ đọc mãi, cho đến khi bóng chiều bắt đầu đậm hơn; bởi giữa rừng trời tối sớm hơn ở nơi trống trải."
  ]
] as const

export const foreignBookQuotes: readonly DailyQuote[] = rows.map(([book, chinese, english, japanese, vietnamese]) => ({
  'zh-CN': chinese, en: english, ja: japanese, vi: vietnamese, source: sources[book],
}))
