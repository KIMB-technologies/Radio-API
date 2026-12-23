<?php
/** 
 * Radio-API
 * https://github.com/KIMB-technologies/Radio-API
 * 
 * (c) 2019 - 2026 KIMB-technologies 
 * https://github.com/KIMB-technologies/
 * 
 * released under the terms of GNU Public License Version 3
 * https://www.gnu.org/licenses/gpl-3.0.txt
 */
defined('HAMARadio') or die('Invalid Endpoint');

/**
 * Inner GUI Code/ Handling of Post and Output of tables
 */
class Inner {

	private $html = array();
	private $login, $data, $radios, $podcasts, $template;

	public function __construct(Login $login, Template $template){
		$this->login = $login;
		$this->data = new Data($login->getId());
		
		$this->radios = $this->data->getRadioList();
		$this->podcasts = $this->data->getPodcastList();

		$this->template = $template;
	}

	public function clearCache() : void {
		if(Config::USE_LOGO_CACHE){
			$this->template->setContent('CLEAR_CACHE', '');

			if(isset($_GET['clear-logo-cache'])){
				$this->html[] = '<span style="color:' . (
						(new RadioLogo())->clearCache() ?  'green;">Cleared logo cache!' : 'red;">Error clearing logo cache!'
					) .'</span>';
			}
		}
	}

	// PHP silently drops all fields after the first max_input_vars ones
	private function isPostTruncated() : bool {
		$count = 0;
		array_walk_recursive($_POST, function () use (&$count) { $count++; });
		return $count >= intval(ini_get('max_input_vars'));
	}

	public function checkPost() : void {
		if($this->isPostTruncated()){
			$this->html[] = '<span style="color:red;">Nothing saved, too many items! Increase <code>max_input_vars</code> in the PHP configuration.</span>';
			return;
		}

		if(isset( $_GET['radios'] )){
			$this->template->setContent('OPEN_RADIO', 'open');

			if(!empty( $_POST['name'] )){
				$this->html[] = '<span style="color:green;">Changed Radio stations!</span>';
			
				$this->radios = array();
				foreach( $_POST['name'] as $id => $name ){
					if( !empty($name) ){
						$this->radios[] = array(
							'name' => self::filterName( $name ),
							'url' => self::filterURL( $_POST['url'][$id] ),
							'logo' => self::filterURL( $_POST['logo'][$id] ),
							'desc' => self::filterName( $_POST['desc'][$id] ),
							'proxy' => isset($_POST['proxy'][$id]) && $_POST['proxy'][$id] == 'yes',
							'type' => !empty($_POST['type'][$id]) && $_POST['type'][$id] == 'nc' ? 'nc' : 'radio',
							'category' => $this->getCategory($id)
						);
					}
				}
				$this->data->setRadioList($this->radios);
			}
		}
		else if(isset( $_GET['podcasts'] ) ){
			$this->template->setContent('OPEN_PODCAST', 'open');
			
			if(!empty( $_POST['name'] )){
				$this->html[] = '<span style="color:green;">Changed podcasts!</span>';

				$this->podcasts = array();
				foreach( $_POST['name'] as $id => $name ){
					if( !empty($name) ){
						$this->podcasts[] = array(
							'name' => self::filterName( $name ),
							'url' => self::filterURL( $_POST['url'][$id] ),
							'finalurl' => isset($_POST['finalurl'][$id]) && $_POST['finalurl'][$id] == 'yes',
							'proxy' => isset($_POST['proxy'][$id]) && $_POST['proxy'][$id] == 'yes',
							'type' => isset($_POST['type'][$id]) && $_POST['type'][$id] == 'nc' ? 'nc' : 'rss',
							'category' => $this->getCategory($id)
						);
					}
				}
				$this->data->setPodcastList($this->podcasts);
			}
		}
		else if( isset( $_GET['merge'] )){
			$this->template->setContent('OPEN_MERGE', 'open');

			$active = isset($_POST['active']) && $_POST['active'] === 'yes';	
			$code = isset($_POST['code']) && Helper::checkValue( $_POST['code'], Id::CODE_PREG ) ? $_POST['code'] : null;

			if(is_null($code) && $active){ // logic check
				$this->html[] = '<span style="color:red;">Cannot merge without code!</span>';
				$active = false;
			}

			// handle and store values
			if($active){ // we know from before that code is set
				if(Id::mergeRadios($this->login->getId(), $code)){
					$this->html[] = '<span style="color:green;">Merge set!</span>';
				}
				else{
					$this->html[] = '<span style="color:red;">Error setting merge!</span>';
				}
			}
			else if( $_SERVER['REQUEST_METHOD'] == 'POST') { // !$active
				if(Id::unmerge($this->login->getId())){
					$this->html[] = '<span style="color:green;">Merge removed!</span>';
				}
				else{
					$this->html[] = '<span style="color:red;">Error removing merge!</span>';
				}
			}
		}
	}

	public function mergeForm() : void {
		// get the ID as if logging in via MAC
		$macId = new Id($this->login->getAll()['mac']);

		// if the radio is merged, the login via MAC/ RID will end at at different ID than the
		//	one used for gui/ backend login
		if($macId->getId() !== $this->login->getId()){
			$this->template->setContent('MERGE_ACTIVE', 'checked');
			$this->template->setContent('MERGED_WITH', $macId->getCode());

			// always open collapsible to inform user
			$this->template->setContent('OPEN_MERGE', 'open');
		}
		// else: default values for MERGED_WITH, MERGE_ACTIVE
	}

	public function radioForm() : void {
		$categories = array_filter(array_unique(array_column($this->radios, 'category')));
		$radios = array();
		$count = 0;
		foreach($this->radios as $key => $radio ){
			$id = ($key+1000);

			$radios[] = array(
				"ID" => $id,
				"COUNT" => $count,
				"NAME" => htmlspecialchars($radio['name'], encoding: 'UTF-8'),
				"URL" => htmlspecialchars($radio['url'], encoding: 'UTF-8'),
				"PROXY_YES" => $radio['proxy'] ? 'checked="checked"' : '',
				"PROXY_NO" => !$radio['proxy'] ? 'checked="checked"' : '',
				"TYPE_RADIO" => $radio['type'] != 'nc' ? 'checked="checked"' : '',
				"TYPE_NC" => $radio['type'] == 'nc' ? 'checked="checked"' : '',
				"LOGO" => htmlspecialchars($radio['logo'], encoding: 'UTF-8'),
				"DESC" => htmlspecialchars($radio['desc'], encoding: 'UTF-8'),
				"CAT_OPTIONS" => array_reduce(
					$categories,
					fn($c, $i) => $c.'<option value="'.$i.'" '.($i === $radio['category'] ? 'selected' : '').'>'.$i.'</option>',
					''
				)
			);
			
			$count++;
		}
		$this->template->setMultipleContent('RadioStations', $radios);
		$this->template->setContent('RADIO_COUNT', (string)$count);
		$this->template->setContent('RADIO_OPTIONS', array_reduce($categories, fn($c, $i) => $c.'<option value="'.$i.'">'.$i.'</option>', '' ));
	}

	public function podcastForm() : void {
		$categories = array_filter(array_unique(array_column($this->podcasts, 'category')));
		$podcasts = array();
		$count = 0;
		foreach($this->podcasts as $key => $pod ){
			$id = ($key+3000);

			$podcasts[] = array(
				"ID" => $id,
				"COUNT" => $count,
				"NAME" => htmlspecialchars($pod['name'], encoding: 'UTF-8'),
				"URL" => htmlspecialchars($pod['url'], encoding: 'UTF-8'),
				"TYPE_RSS" => $pod['type'] == 'rss' ? 'checked="checked"' : '',
				"TYPE_NC" => $pod['type'] == 'nc' ? 'checked="checked"' : '',
				"ENDURL_YES" => $pod['finalurl'] ? 'checked="checked"' : '',
				"ENDURL_NO" => !$pod['finalurl'] ? 'checked="checked"' : '',
				"PROXY_YES" => $pod['proxy'] ? 'checked="checked"' : '',
				"PROXY_NO" => !$pod['proxy'] ? 'checked="checked"' : '',
				"CAT_OPTIONS" => array_reduce(
						$categories,
						fn($c, $i) => $c.'<option value="'.$i.'" '.($i === $pod['category'] ? 'selected' : '').'>'.$i.'</option>',
						''
					)
			);
			
			$count++;
		}
		$this->template->setMultipleContent('Podcasts', $podcasts);
		$this->template->setContent('PODCAST_COUNT', (string)$count);
		$this->template->setContent('PODCAST_OPTIONS', array_reduce($categories, fn($c, $i) => $c.'<option value="'.$i.'">'.$i.'</option>', '' ));
	}

	public function outputMessages() : void {
		$this->template->setContent('ADD_HTML', implode(PHP_EOL, $this->html));
	}

	// ==== //

	public static function filterURL(string $url) : string {
		$url = filter_var( $url, FILTER_VALIDATE_URL) && preg_match('/^https?:\/\//i', $url) === 1 ? substr( $url , 0, 1000) : 'invalid';
		return empty($url) ? '' : $url;
	}

	public static function filterName(string $name): string{
		// $name = str_replace( ['ä','ü','ß','ö','Ä','Ü','Ö'], ['ae','ue','ss','oe','Ae','Ue','Oe'], $name);
		// limit to 200 bytes, but do not split multibyte chars (json_encode fails on invalid UTF-8)
		$name = mb_strcut( preg_replace(
			'/[^ -\x{2122}]/u',
			// pattern inspired from
			//	https://stackoverflow.com/a/43106144 by mickmackusa
			//	CC BY-SA, https://creativecommons.org/licenses/by-sa/3.0/
			'', $name
		) ?? '', 0, 200, 'UTF-8' );
		
		return empty($name) ? 'empty' : $name;
	}

	public static function filterCategory(string $cat) : string{
		$cat = self::filterName($cat);
		$cat = preg_replace( '/[^0-9A-Za-z \-\,]/', '',  $cat );
		return empty($cat) ? 'empty' : $cat;
	}

	private function getCategory(int $post_id): string {
		if($_POST['cat'][$post_id] === '*root') {
			return "";
		}
		else {
			return self::filterCategory(
				$_POST['cat'][$post_id] === '*new' ?
					$_POST['new_cat'][$post_id] : $_POST['cat'][$post_id]
			);
		}
	}
}
?>