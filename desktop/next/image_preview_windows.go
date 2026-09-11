//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"

	"reasonix/internal/proc"
	"reasonix/internal/secrets"
)

// A separate WPF window is used here because Wails v2 owns one WebView window.
// An HTML overlay can imitate the chrome but can never cross the main window's
// edge, which is precisely where a reference image is most useful.
func openNativeImagePreview(path, title string) (bool, error) {
	powershell, err := exec.LookPath("powershell.exe")
	if err != nil {
		return false, nil
	}
	script, err := writeImagePowerShell(imageTaskbarPowerShell + imagePreviewPowerShell)
	if err != nil {
		return false, err
	}
	icon := ""
	if exe, exeErr := os.Executable(); exeErr == nil {
		candidate := filepath.Join(filepath.Dir(exe), "appicon.ico")
		if _, statErr := os.Stat(candidate); statErr == nil {
			icon = candidate
		}
	}
	cmd := exec.Command(powershell, "-NoProfile", "-NonInteractive", "-STA", "-ExecutionPolicy", "Bypass", "-File", script)
	cmd.Env = append(secrets.ProcessEnv(),
		"REASONIX_PREVIEW_IMAGE="+path,
		"REASONIX_PREVIEW_TITLE="+title,
		"REASONIX_PREVIEW_ICON="+icon,
		"REASONIX_PREVIEW_APP_ID="+reasonixStudioAppUserModelID,
	)
	proc.HideWindow(cmd)
	if err := cmd.Start(); err != nil {
		_ = os.Remove(script)
		return false, err
	}
	go func() {
		_ = cmd.Wait()
		_ = os.Remove(script)
	}()
	return true, nil
}

func writeImagePowerShell(script string) (path string, err error) {
	f, err := os.CreateTemp("", "reasonix-image-*.ps1")
	if err != nil {
		return "", err
	}
	path = f.Name()
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	// Windows PowerShell 5.1 needs a BOM to decode the Chinese menu labels as
	// UTF-8 when a script is supplied through -File.
	if _, err = f.Write(append([]byte{0xef, 0xbb, 0xbf}, []byte(script)...)); err != nil {
		return "", err
	}
	return path, nil
}

// Keep the PowerShell-hosted viewer grouped under Reasonix instead of the
// PowerShell taskbar identity. This deliberately has no WPF references: an
// explicit Add-Type reference list made Windows PowerShell 5.1 reject the old
// combined clipboard/taskbar helper and silently disabled both features.
const imageTaskbarPowerShell = `
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;

public static class ReasonixTaskbarIdentity {
  [DllImport("shell32.dll", CharSet = CharSet.Unicode)]
  static extern int SetCurrentProcessExplicitAppUserModelID(string appID);

  public static void Apply(string appID) {
    if (!String.IsNullOrWhiteSpace(appID)) SetCurrentProcessExplicitAppUserModelID(appID);
  }
}
'@
`

const imagePreviewPowerShell = `
Add-Type -AssemblyName PresentationFramework,PresentationCore,WindowsBase
try { [ReasonixTaskbarIdentity]::Apply($env:REASONIX_PREVIEW_APP_ID) } catch {}

$xaml = @'
<Window xmlns="http://schemas.microsoft.com/winfx/2006/xaml/presentation"
        xmlns:x="http://schemas.microsoft.com/winfx/2006/xaml"
        WindowStyle="None" AllowsTransparency="True" Background="Transparent"
        ResizeMode="CanResizeWithGrip" Width="900" Height="650" MinWidth="380" MinHeight="260"
        ShowInTaskbar="True" WindowStartupLocation="CenterScreen">
	<Window.Resources>
	  <Style x:Key="CaptionButton" TargetType="{x:Type Button}">
		<Setter Property="Foreground" Value="#D8FFFFFF"/>
		<Setter Property="Background" Value="Transparent"/>
		<Setter Property="BorderThickness" Value="0"/>
		<Setter Property="Template">
		  <Setter.Value>
			<ControlTemplate TargetType="{x:Type Button}">
			  <Border Name="Surface" Background="{TemplateBinding Background}">
				<ContentPresenter HorizontalAlignment="Center" VerticalAlignment="Center"/>
			  </Border>
			  <ControlTemplate.Triggers>
				<Trigger Property="IsMouseOver" Value="True"><Setter TargetName="Surface" Property="Background" Value="#24FFFFFF"/></Trigger>
				<Trigger Property="IsPressed" Value="True"><Setter TargetName="Surface" Property="Background" Value="#38FFFFFF"/></Trigger>
			  </ControlTemplate.Triggers>
			</ControlTemplate>
		  </Setter.Value>
		</Setter>
	  </Style>
	</Window.Resources>
  <Border Name="Frame" CornerRadius="13" BorderThickness="1" BorderBrush="#4AFFFFFF" Background="#D9111317">
    <Grid>
      <Grid.RowDefinitions><RowDefinition Height="44"/><RowDefinition Height="*"/></Grid.RowDefinitions>
      <Grid Name="TitleBar" Grid.Row="0" Background="#B8171A1F">
        <Grid.ColumnDefinitions><ColumnDefinition Width="*"/><ColumnDefinition Width="Auto"/></Grid.ColumnDefinitions>
        <TextBlock Name="Title" Margin="15,0,12,0" VerticalAlignment="Center" Foreground="#E8FFFFFF"
                   FontFamily="Segoe UI" FontSize="12" FontWeight="SemiBold" TextTrimming="CharacterEllipsis"/>
        <StackPanel Grid.Column="1" Orientation="Horizontal">
		  <Button Name="Minimize" Width="46" Height="44" Style="{StaticResource CaptionButton}">
            <Path Width="12" Height="12" Stretch="Uniform" Stroke="{Binding Foreground, RelativeSource={RelativeSource AncestorType=Button}}" StrokeThickness="1" Data="M1,8 L11,8"/>
          </Button>
		  <Button Name="Maximize" Width="46" Height="44" Style="{StaticResource CaptionButton}">
            <Path Name="MaxIcon" Width="12" Height="12" Stretch="Uniform" Stroke="{Binding Foreground, RelativeSource={RelativeSource AncestorType=Button}}" StrokeThickness="1" Data="M1,1 L11,1 L11,11 L1,11 Z"/>
          </Button>
		  <Button Name="Close" Width="46" Height="44" Style="{StaticResource CaptionButton}">
            <Path Width="12" Height="12" Stretch="Uniform" Stroke="{Binding Foreground, RelativeSource={RelativeSource AncestorType=Button}}" StrokeThickness="1" Data="M1,1 L11,11 M11,1 L1,11"/>
          </Button>
        </StackPanel>
      </Grid>
      <Grid Name="Viewport" Grid.Row="1" ClipToBounds="True" Background="#7004070A">
        <Image Name="Photo" Stretch="Uniform" RenderTransformOrigin="0.5,0.5">
          <Image.RenderTransform>
            <TransformGroup><ScaleTransform/><TranslateTransform/></TransformGroup>
          </Image.RenderTransform>
        </Image>
        <Border Name="ZoomBadge" HorizontalAlignment="Right" VerticalAlignment="Bottom" Margin="0,0,14,14"
                Padding="8,5" CornerRadius="7" Background="#C412151A" Visibility="Collapsed">
          <TextBlock Name="ZoomText" Foreground="#E8FFFFFF" FontFamily="Consolas" FontSize="11" FontWeight="SemiBold"/>
        </Border>
      </Grid>
    </Grid>
  </Border>
</Window>
'@

$reader = New-Object System.Xml.XmlNodeReader ([xml]$xaml)
$window = [Windows.Markup.XamlReader]::Load($reader)
$frame = $window.FindName('Frame')
$titleBar = $window.FindName('TitleBar')
$title = $window.FindName('Title')
$minimize = $window.FindName('Minimize')
$maximize = $window.FindName('Maximize')
$maxIcon = $window.FindName('MaxIcon')
$close = $window.FindName('Close')
$viewport = $window.FindName('Viewport')
$photo = $window.FindName('Photo')
$badge = $window.FindName('ZoomBadge')
$zoomText = $window.FindName('ZoomText')
$transforms = $photo.RenderTransform
$scaleTransform = $transforms.Children[0]
$translateTransform = $transforms.Children[1]

$contextMenu = New-Object Windows.Controls.ContextMenu
$copyItem = New-Object Windows.Controls.MenuItem
$copyItem.Header = '复制图片'
$contextMenu.Items.Add($copyItem) | Out-Null
$copyAddressItem = New-Object Windows.Controls.MenuItem
$copyAddressItem.Header = '复制图片地址'
$contextMenu.Items.Add($copyAddressItem) | Out-Null
$photo.ContextMenu = $contextMenu

$title.Text = $env:REASONIX_PREVIEW_TITLE
$window.Title = $env:REASONIX_PREVIEW_TITLE
if ($env:REASONIX_PREVIEW_ICON -and (Test-Path -LiteralPath $env:REASONIX_PREVIEW_ICON)) {
  try { $window.Icon = [Windows.Media.Imaging.BitmapFrame]::Create([Uri]$env:REASONIX_PREVIEW_ICON) } catch {}
}

$stream = [IO.File]::OpenRead($env:REASONIX_PREVIEW_IMAGE)
try {
  $bitmap = New-Object Windows.Media.Imaging.BitmapImage
  $bitmap.BeginInit()
  $bitmap.CacheOption = [Windows.Media.Imaging.BitmapCacheOption]::OnLoad
  $bitmap.StreamSource = $stream
  $bitmap.EndInit()
  $bitmap.Freeze()
  $photo.Source = $bitmap
} finally { $stream.Dispose() }

$copyItem.Add_Click({
  try {
    $bytes = [IO.File]::ReadAllBytes($env:REASONIX_PREVIEW_IMAGE)
    $isPng = $bytes.Length -ge 8 -and $bytes[0] -eq 137 -and $bytes[1] -eq 80 -and $bytes[2] -eq 78 -and $bytes[3] -eq 71 -and $bytes[4] -eq 13 -and $bytes[5] -eq 10 -and $bytes[6] -eq 26 -and $bytes[7] -eq 10
    if (-not $isPng) {
      $encoder = New-Object Windows.Media.Imaging.PngBitmapEncoder
      $encoder.Frames.Add([Windows.Media.Imaging.BitmapFrame]::Create($bitmap))
      $encoded = New-Object IO.MemoryStream
      $encoder.Save($encoded)
      $bytes = $encoded.ToArray()
      $encoded.Dispose()
    }
    $script:clipboardStream = New-Object IO.MemoryStream (,[byte[]]$bytes)
    $data = New-Object Windows.DataObject
    $data.SetData('PNG', $script:clipboardStream)
    $data.SetImage($bitmap)
    [Windows.Clipboard]::SetDataObject($data, $true)
  } catch {}
})
$copyAddressItem.Add_Click({
  try { [Windows.Clipboard]::SetText($env:REASONIX_PREVIEW_IMAGE) } catch {}
})

$scale = 1.0
$panX = 0.0
$panY = 0.0
$dragging = $false
$lastPoint = $null
$timer = New-Object Windows.Threading.DispatcherTimer
$timer.Interval = [TimeSpan]::FromMilliseconds(1200)
$timer.Add_Tick({ $timer.Stop(); $badge.Visibility = 'Collapsed' })

function Bounds {
  $vw = [Math]::Max(1.0, $viewport.ActualWidth)
  $vh = [Math]::Max(1.0, $viewport.ActualHeight)
  $iw = [Math]::Max(1.0, [double]$bitmap.PixelWidth)
  $ih = [Math]::Max(1.0, [double]$bitmap.PixelHeight)
  $fit = [Math]::Min($vw / $iw, $vh / $ih)
  return @([Math]::Max(0.0, ($iw * $fit * $scale - $vw) / 2.0), [Math]::Max(0.0, ($ih * $fit * $scale - $vh) / 2.0))
}
function ClampPan {
  $bound = Bounds
  $script:panX = [Math]::Max(-$bound[0], [Math]::Min($bound[0], $script:panX))
  $script:panY = [Math]::Max(-$bound[1], [Math]::Min($bound[1], $script:panY))
  $translateTransform.X = $script:panX
  $translateTransform.Y = $script:panY
}
function ToggleMaximize {
  if ($window.WindowState -eq 'Maximized') {
    $window.WindowState = 'Normal'; $maxIcon.Data = [Windows.Media.Geometry]::Parse('M1,1 L11,1 L11,11 L1,11 Z'); $frame.CornerRadius = 13
  } else {
    $window.WindowState = 'Maximized'; $maxIcon.Data = [Windows.Media.Geometry]::Parse('M3,1 L11,1 L11,9 M1,3 L9,3 L9,11 L1,11 Z'); $frame.CornerRadius = 0
  }
}

$minimize.Add_Click({ $window.WindowState = 'Minimized' })
$maximize.Add_Click({ ToggleMaximize })
$close.Add_Click({ $window.Close() })
$titleBar.Add_MouseLeftButtonDown({
  $source = $_.OriginalSource
  while ($source) {
    if ($source -is [Windows.Controls.Button]) { return }
    $source = [Windows.Media.VisualTreeHelper]::GetParent($source)
  }
  if ($_.ClickCount -eq 2) { ToggleMaximize; return }
  try { $window.DragMove() } catch {}
})

$viewport.Add_MouseWheel({
  if ($_.Delta -gt 0) { $script:scale = [Math]::Min(8.0, $script:scale * 1.18) }
  else { $script:scale = [Math]::Max(0.25, $script:scale / 1.18) }
  $scaleTransform.ScaleX = $script:scale
  $scaleTransform.ScaleY = $script:scale
  ClampPan
  $zoomText.Text = ('{0}%' -f [Math]::Round($script:scale * 100))
  $badge.Visibility = 'Visible'
  $timer.Stop(); $timer.Start()
  $_.Handled = $true
})
$viewport.Add_MouseLeftButtonDown({
  $bound = Bounds
  if ($bound[0] -le 0 -and $bound[1] -le 0) { return }
  $script:dragging = $true
  $script:lastPoint = $_.GetPosition($viewport)
  $viewport.CaptureMouse() | Out-Null
  $viewport.Cursor = 'SizeAll'
  $_.Handled = $true
})
$viewport.Add_MouseMove({
  if (-not $script:dragging) { return }
  $point = $_.GetPosition($viewport)
  $script:panX += $point.X - $script:lastPoint.X
  $script:panY += $point.Y - $script:lastPoint.Y
  $script:lastPoint = $point
  ClampPan
})
$viewport.Add_MouseLeftButtonUp({
  $script:dragging = $false
  $viewport.ReleaseMouseCapture()
  $viewport.Cursor = 'Arrow'
})
$viewport.Add_SizeChanged({ ClampPan })

$window.ShowDialog() | Out-Null
`
